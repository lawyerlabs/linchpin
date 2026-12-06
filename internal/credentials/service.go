package credentials

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/models"
)

// Service seals and opens tenant credentials (ADR-007). Values are decrypted only inside the
// server process: List never returns a secret, and Resolve is for outbound calls only.
type Service struct {
	repo      Repository
	keys      *MasterKeys
	providers ProviderSource
	now       func() time.Time
}

var newGormDBFromPool = database.NewGormDBFromPool

// NewService creates a credential service backed by the database.
func NewService(pool *pgxpool.Pool, keys *MasterKeys) *Service {
	if pool == nil {
		return NewServiceWithRepository(nil, keys)
	}
	gormDB, err := newGormDBFromPool(context.Background(), pool)
	if err != nil {
		panic(fmt.Errorf("create credential GORM repository: %w", err))
	}
	return NewServiceWithRepository(NewGORMRepository(gormDB), keys)
}

// NewServiceWithRepository creates a credential service with a custom repository.
func NewServiceWithRepository(repo Repository, keys *MasterKeys) *Service {
	return &Service{repo: repo, keys: keys, providers: CoreProviders, now: time.Now}
}

// InTransaction shares one transaction between a credential change and its administrative audit.
func (s *Service) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.repo.InTransaction(ctx, fn)
}

// WithProviders replaces the provider source, for example to add plugin providers.
func (s *Service) WithProviders(source ProviderSource) *Service {
	s.providers = source
	return s
}

// Configured reports whether the operator supplied a master key and a database.
func (s *Service) Configured() bool {
	return s != nil && s.keys != nil && s.repo != nil
}

func (s *Service) ready() error {
	if !s.Configured() {
		return ErrNotConfigured
	}
	return nil
}

// Providers lists the providers available to a tenant.
func (s *Service) Providers(ctx context.Context, tenantID string) ([]Provider, error) {
	return s.providers(ctx, tenantID)
}

// aiEntry describes a named AI entry. Any valid ai.<slug> can be created by an admin.
func aiEntry(id string) Provider {
	return Provider{ID: id, Label: id, Description: "An OpenAI-compatible chat completions endpoint for workspace agents.", Fields: aiEntryFields()}
}

func (s *Service) provider(ctx context.Context, tenantID, providerID string) (*Provider, error) {
	providers, err := s.providers(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range providers {
		if providers[i].ID == providerID {
			return &providers[i], nil
		}
	}
	if IsAIProvider(providerID) && providerID != ProviderAI {
		provider := aiEntry(providerID)
		return &provider, nil
	}
	return nil, ErrUnknownProvider
}

// List describes every available provider and any stored values, without revealing secrets.
func (s *Service) List(ctx context.Context, tenantID string) ([]ProviderStatus, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	providers, err := s.providers(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListCredentials(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	stored := map[string]map[string]models.TenantCredential{}
	for _, row := range rows {
		if stored[row.Provider] == nil {
			stored[row.Provider] = map[string]models.TenantCredential{}
		}
		stored[row.Provider][row.Field] = row
	}
	// Named AI entries stored by an admin are offered even when the source does not list them.
	for id := range stored {
		if !IsAIProvider(id) || id == ProviderAI || listed(providers, id) {
			continue
		}
		providers = append(providers, aiEntry(id))
	}

	var dataKey []byte
	openValue := func(row models.TenantCredential) (string, error) {
		if dataKey == nil {
			key, err := s.dataKey(ctx, tenantID, false)
			if err != nil {
				return "", err
			}
			dataKey = key
		}
		plaintext, err := open(dataKey, row.Ciphertext, row.Nonce, credentialAAD(row.TenantID, row.Provider, row.Field))
		return string(plaintext), err
	}

	acks, err := s.repo.ListAcknowledgements(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	acknowledged := map[string]*Acknowledgement{}
	for _, ack := range acks {
		by := ""
		if ack.AcknowledgedBy != nil {
			by = *ack.AcknowledgedBy
		}
		acknowledged[ack.Provider] = &Acknowledgement{AcknowledgedBy: by, AcknowledgedAt: ack.AcknowledgedAt}
	}

	statuses := make([]ProviderStatus, 0, len(providers))
	for _, provider := range providers {
		status, err := describe(provider, stored[provider.ID], true, openValue)
		if err != nil {
			return nil, err
		}
		if IsAIProvider(provider.ID) && provider.ID != ProviderAI {
			// A named entry is labeled by the admin's stored label, not its ID.
			for _, field := range status.Fields {
				if field.Name == FieldLabel && field.Value != "" {
					status.Label = field.Value
				}
			}
		}
		status.Acknowledgement = acknowledged[provider.ID]
		statuses = append(statuses, status)
		delete(stored, provider.ID)
	}
	orphans := make([]string, 0, len(stored))
	for id := range stored {
		orphans = append(orphans, id)
	}
	sort.Strings(orphans)
	for _, id := range orphans {
		provider := Provider{ID: id, Label: id}
		for name := range stored[id] {
			provider.Fields = append(provider.Fields, Field{Name: name, Label: name, Secret: true})
		}
		sort.Slice(provider.Fields, func(i, j int) bool { return provider.Fields[i].Name < provider.Fields[j].Name })
		status, _ := describe(provider, stored[id], false, openValue)
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func listed(providers []Provider, id string) bool {
	for _, provider := range providers {
		if provider.ID == id {
			return true
		}
	}
	return false
}

func describe(provider Provider, stored map[string]models.TenantCredential, available bool, openValue func(models.TenantCredential) (string, error)) (ProviderStatus, error) {
	status := ProviderStatus{ID: provider.ID, Label: provider.Label, Description: provider.Description, Available: available, Configured: available}
	for _, field := range provider.Fields {
		fieldStatus := FieldStatus{Field: field}
		if row, ok := stored[field.Name]; ok {
			fieldStatus.Configured = true
			fieldStatus.Last4 = row.Last4
			fieldStatus.UpdatedBy = row.UpdatedBy
			updatedAt := row.UpdatedAt
			fieldStatus.UpdatedAt = &updatedAt
			if !field.Secret {
				value, err := openValue(row)
				if err != nil {
					return ProviderStatus{}, err
				}
				fieldStatus.Value = value
			}
		} else if !field.Optional {
			status.Configured = false
		}
		status.Fields = append(status.Fields, fieldStatus)
	}
	return status, nil
}

// Put stores or replaces some of a provider's fields. Fields left out keep their values, and
// every required field must be set once the change is applied.
func (s *Service) Put(ctx context.Context, tenantID, userID, providerID string, values map[string]string) error {
	if err := s.ready(); err != nil {
		return err
	}
	provider, err := s.provider(ctx, tenantID, providerID)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		return &ValidationError{Message: "no values to save"}
	}
	if IsAIProvider(providerID) && values[FieldBaseURL] != "" && strings.TrimSpace(values[FieldAPIKey]) == "" {
		return &ValidationError{Message: "enter the provider API key when setting the endpoint"}
	}
	fields := map[string]Field{}
	for _, field := range provider.Fields {
		fields[field.Name] = field
	}
	for name, value := range values {
		if _, ok := fields[name]; !ok {
			return &ValidationError{Message: fmt.Sprintf("unknown field %q", name)}
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return &ValidationError{Message: fmt.Sprintf("%s is empty", fields[name].Label)}
		}
		if len(value) > MaxValueLength {
			return &ValidationError{Message: fmt.Sprintf("%s is too long", fields[name].Label)}
		}
		values[name] = value
	}

	existing, err := s.repo.ListCredentials(ctx, tenantID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, row := range existing {
		if row.Provider == providerID {
			have[row.Field] = true
		}
	}
	for _, field := range provider.Fields {
		if _, ok := values[field.Name]; !ok && !have[field.Name] && !field.Optional {
			return &ValidationError{Message: fmt.Sprintf("%s is required", field.Label)}
		}
	}

	dataKey, err := s.dataKey(ctx, tenantID, true)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	var updatedBy *string
	if userID != "" {
		updatedBy = &userID
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]models.TenantCredential, 0, len(values))
	for _, name := range names {
		ciphertext, nonce, err := seal(dataKey, []byte(values[name]), credentialAAD(tenantID, providerID, name))
		if err != nil {
			return err
		}
		last4 := ""
		if fields[name].Secret {
			last4 = lastFour(values[name])
		}
		rows = append(rows, models.TenantCredential{
			TenantID: tenantID, Provider: providerID, Field: name,
			Ciphertext: ciphertext, Nonce: nonce, Last4: last4, UpdatedBy: updatedBy, UpdatedAt: now,
		})
	}
	return s.repo.UpsertCredentials(ctx, rows)
}

// Delete removes every stored field of a provider. It works for providers that are no longer
// offered too, so stale secrets can always be removed.
func (s *Service) Delete(ctx context.Context, tenantID, providerID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := s.repo.LockProvider(ctx, tenantID, providerID); err != nil {
		return err
	}
	assignments, err := s.repo.ListAssignments(ctx, tenantID)
	if err != nil {
		return err
	}
	for _, assignment := range assignments {
		if assignment.Provider == providerID {
			return ErrProviderAssigned
		}
	}
	removed, err := s.repo.DeleteProvider(ctx, tenantID, providerID)
	if err != nil {
		return err
	}
	if removed == 0 {
		return ErrNotFound
	}
	return nil
}

// Acknowledge records an admin's consent to send workspace data to a provider.
func (s *Service) Acknowledge(ctx context.Context, tenantID, userID, providerID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if _, err := s.provider(ctx, tenantID, providerID); err != nil {
		return err
	}
	var by *string
	if userID != "" {
		by = &userID
	}
	return s.repo.UpsertAcknowledgement(ctx, &models.TenantProviderAcknowledgement{
		TenantID: tenantID, Provider: providerID, AcknowledgedBy: by, AcknowledgedAt: s.now().UTC(),
	})
}

// WithdrawAcknowledgement stops credentials for a provider from being released.
func (s *Service) WithdrawAcknowledgement(ctx context.Context, tenantID, providerID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	removed, err := s.repo.DeleteAcknowledgement(ctx, tenantID, providerID)
	if err != nil {
		return err
	}
	if removed == 0 {
		return ErrNotFound
	}
	return nil
}

// Resolve decrypts a provider's values for one outbound call and records the release, or the
// refusal, in the provider call audit. Call it at the moment of the call and never return the
// result to a client or a log.
func (s *Service) Resolve(ctx context.Context, call Call) (map[string]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	values, err := s.resolve(ctx, call.TenantID, call.Provider)
	if errors.Is(err, ErrUnknownProvider) {
		return nil, err
	}
	outcome := OutcomeReleased
	if err != nil {
		outcome = OutcomeRefused
	}
	var userID *string
	if call.UserID != "" {
		userID = &call.UserID
	}
	if auditErr := s.repo.InsertCallAudit(ctx, &models.ProviderCallAudit{
		ID: uuid.NewString(), TenantID: call.TenantID, UserID: userID, Provider: call.Provider,
		Feature: call.Feature, Outcome: outcome, CreatedAt: s.now().UTC(),
	}); auditErr != nil {
		return nil, auditErr
	}
	return values, err
}

func (s *Service) resolve(ctx context.Context, tenantID, providerID string) (map[string]string, error) {
	provider, err := s.provider(ctx, tenantID, providerID)
	if err != nil {
		return nil, err
	}
	acks, err := s.repo.ListAcknowledgements(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	acknowledged := false
	for _, ack := range acks {
		acknowledged = acknowledged || ack.Provider == providerID
	}
	rows, err := s.repo.ListCredentials(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	stored := map[string]models.TenantCredential{}
	for _, row := range rows {
		if row.Provider == providerID {
			stored[row.Field] = row
		}
	}
	for _, field := range provider.Fields {
		if _, ok := stored[field.Name]; !ok && !field.Optional {
			return nil, ErrProviderNotConfigured
		}
	}
	if !acknowledged {
		return nil, ErrNotAcknowledged
	}
	dataKey, err := s.dataKey(ctx, tenantID, false)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, field := range provider.Fields {
		row, ok := stored[field.Name]
		if !ok {
			continue
		}
		plaintext, err := open(dataKey, row.Ciphertext, row.Nonce, credentialAAD(tenantID, providerID, field.Name))
		if err != nil {
			return nil, err
		}
		values[field.Name] = string(plaintext)
	}
	return values, nil
}

// Seal encrypts a value that another feature stores itself, such as a webhook signing secret.
// The purpose string must be unique to the row so ciphertexts cannot be swapped.
func (s *Service) Seal(ctx context.Context, tenantID, purpose, plaintext string) (ciphertext, nonce []byte, err error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	dataKey, err := s.dataKey(ctx, tenantID, true)
	if err != nil {
		return nil, nil, err
	}
	return seal(dataKey, []byte(plaintext), purposeAAD(tenantID, purpose))
}

// Open decrypts a value sealed with Seal for the same tenant and purpose.
func (s *Service) Open(ctx context.Context, tenantID, purpose string, ciphertext, nonce []byte) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	dataKey, err := s.dataKey(ctx, tenantID, false)
	if err != nil {
		return "", err
	}
	plaintext, err := open(dataKey, ciphertext, nonce, purposeAAD(tenantID, purpose))
	return string(plaintext), err
}

// Rewrap re-encrypts every tenant data key under the current master key version. Stored values
// are untouched. It returns how many keys changed.
func (s *Service) Rewrap(ctx context.Context) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	keys, err := s.repo.ListDataKeys(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	for i := range keys {
		key := &keys[i]
		if key.MasterKeyVersion == s.keys.Current() {
			continue
		}
		plain, err := s.unwrap(key)
		if err != nil {
			return changed, fmt.Errorf("tenant %s: %w", key.TenantID, err)
		}
		if err := s.wrap(key, plain); err != nil {
			return changed, err
		}
		if err := s.repo.UpdateDataKey(ctx, key); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// dataKey returns the tenant's plaintext data key, creating one when create is set.
func (s *Service) dataKey(ctx context.Context, tenantID string, create bool) ([]byte, error) {
	key, err := s.repo.GetDataKey(ctx, tenantID)
	if errors.Is(err, ErrNotFound) && create {
		plain, genErr := newKey()
		if genErr != nil {
			return nil, genErr
		}
		fresh := &models.TenantDataKey{TenantID: tenantID}
		if err := s.wrap(fresh, plain); err != nil {
			return nil, err
		}
		fresh.CreatedAt = fresh.UpdatedAt
		if err := s.repo.CreateDataKey(ctx, fresh); err != nil {
			return nil, err
		}
		// Another request may have created the key first; read whichever one won.
		key, err = s.repo.GetDataKey(ctx, tenantID)
	}
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrProviderNotConfigured
		}
		return nil, err
	}
	return s.unwrap(key)
}

func (s *Service) wrap(key *models.TenantDataKey, plain []byte) error {
	master, err := s.keys.key(s.keys.Current())
	if err != nil {
		return err
	}
	wrapped, nonce, err := seal(master, plain, dataKeyAAD(key.TenantID))
	if err != nil {
		return err
	}
	key.WrappedKey, key.WrapNonce, key.MasterKeyVersion, key.UpdatedAt = wrapped, nonce, s.keys.Current(), s.now().UTC()
	return nil
}

func (s *Service) unwrap(key *models.TenantDataKey) ([]byte, error) {
	master, err := s.keys.key(key.MasterKeyVersion)
	if err != nil {
		return nil, err
	}
	return open(master, key.WrappedKey, key.WrapNonce, dataKeyAAD(key.TenantID))
}

func dataKeyAAD(tenantID string) string { return "data-key|" + tenantID }

func credentialAAD(tenantID, provider, field string) string {
	return "credential|" + tenantID + "|" + provider + "|" + field
}

func purposeAAD(tenantID, purpose string) string { return "sealed|" + tenantID + "|" + purpose }

// lastFour shows the end of a secret so admins can tell keys apart. Short secrets show nothing.
func lastFour(value string) string {
	if utf8.RuneCountInString(value) < 12 {
		return ""
	}
	runes := []rune(value)
	return string(runes[len(runes)-4:])
}
