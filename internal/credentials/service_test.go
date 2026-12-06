package credentials

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/models"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var errBoom = errors.New("boom")

type fakeRepo struct {
	dataKeys map[string]models.TenantDataKey
	creds    map[string]models.TenantCredential
	acks     map[string]models.TenantProviderAcknowledgement
	audits   []models.ProviderCallAudit
	assigns  map[string]models.AgentModelAssignment
	fail     map[string]error
	// secondGetFails makes the read after a data key insert fail.
	secondGetFails bool
	gets           int
}

func (r *fakeRepo) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		dataKeys: map[string]models.TenantDataKey{},
		creds:    map[string]models.TenantCredential{},
		acks:     map[string]models.TenantProviderAcknowledgement{},
		assigns:  map[string]models.AgentModelAssignment{},
		fail:     map[string]error{},
	}
}

func (r *fakeRepo) GetDataKey(_ context.Context, tenantID string) (*models.TenantDataKey, error) {
	r.gets++
	if err := r.fail["GetDataKey"]; err != nil {
		return nil, err
	}
	if r.secondGetFails && r.gets == 2 {
		return nil, errBoom
	}
	key, ok := r.dataKeys[tenantID]
	if !ok {
		return nil, ErrNotFound
	}
	return &key, nil
}

func (r *fakeRepo) CreateDataKey(_ context.Context, key *models.TenantDataKey) error {
	if err := r.fail["CreateDataKey"]; err != nil {
		return err
	}
	if _, exists := r.dataKeys[key.TenantID]; !exists {
		r.dataKeys[key.TenantID] = *key
	}
	return nil
}

func (r *fakeRepo) ListDataKeys(context.Context) ([]models.TenantDataKey, error) {
	if err := r.fail["ListDataKeys"]; err != nil {
		return nil, err
	}
	keys := make([]models.TenantDataKey, 0, len(r.dataKeys))
	for _, key := range r.dataKeys {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].TenantID < keys[j].TenantID })
	return keys, nil
}

func (r *fakeRepo) UpdateDataKey(_ context.Context, key *models.TenantDataKey) error {
	if err := r.fail["UpdateDataKey"]; err != nil {
		return err
	}
	r.dataKeys[key.TenantID] = *key
	return nil
}

func (r *fakeRepo) ListCredentials(_ context.Context, tenantID string) ([]models.TenantCredential, error) {
	if err := r.fail["ListCredentials"]; err != nil {
		return nil, err
	}
	var rows []models.TenantCredential
	for _, row := range r.creds {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Provider+rows[i].Field < rows[j].Provider+rows[j].Field })
	return rows, nil
}

func (r *fakeRepo) UpsertCredentials(_ context.Context, rows []models.TenantCredential) error {
	if err := r.fail["UpsertCredentials"]; err != nil {
		return err
	}
	for _, row := range rows {
		r.creds[row.TenantID+"|"+row.Provider+"|"+row.Field] = row
	}
	return nil
}

func (r *fakeRepo) DeleteProvider(_ context.Context, tenantID, provider string) (int64, error) {
	if err := r.fail["DeleteProvider"]; err != nil {
		return 0, err
	}
	var removed int64
	for key, row := range r.creds {
		if row.TenantID == tenantID && row.Provider == provider {
			delete(r.creds, key)
			removed++
		}
	}
	return removed, nil
}

func (r *fakeRepo) ListAcknowledgements(_ context.Context, tenantID string) ([]models.TenantProviderAcknowledgement, error) {
	if err := r.fail["ListAcknowledgements"]; err != nil {
		return nil, err
	}
	var rows []models.TenantProviderAcknowledgement
	for _, row := range r.acks {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (r *fakeRepo) UpsertAcknowledgement(_ context.Context, ack *models.TenantProviderAcknowledgement) error {
	if err := r.fail["UpsertAcknowledgement"]; err != nil {
		return err
	}
	r.acks[ack.TenantID+"|"+ack.Provider] = *ack
	return nil
}

func (r *fakeRepo) DeleteAcknowledgement(_ context.Context, tenantID, provider string) (int64, error) {
	if err := r.fail["DeleteAcknowledgement"]; err != nil {
		return 0, err
	}
	if _, ok := r.acks[tenantID+"|"+provider]; !ok {
		return 0, nil
	}
	delete(r.acks, tenantID+"|"+provider)
	return 1, nil
}

func (r *fakeRepo) InsertCallAudit(_ context.Context, row *models.ProviderCallAudit) error {
	if err := r.fail["InsertCallAudit"]; err != nil {
		return err
	}
	r.audits = append(r.audits, *row)
	return nil
}

func (r *fakeRepo) ListAssignments(_ context.Context, tenantID string) ([]models.AgentModelAssignment, error) {
	if err := r.fail["ListAssignments"]; err != nil {
		return nil, err
	}
	var rows []models.AgentModelAssignment
	for _, row := range r.assigns {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (r *fakeRepo) GetAssignment(_ context.Context, tenantID, agentID string) (*models.AgentModelAssignment, error) {
	if err := r.fail["GetAssignment"]; err != nil {
		return nil, err
	}
	row, ok := r.assigns[tenantID+"|"+agentID]
	if !ok {
		return nil, ErrNotFound
	}
	return &row, nil
}

func (r *fakeRepo) UpsertAssignment(_ context.Context, row *models.AgentModelAssignment) error {
	if err := r.fail["UpsertAssignment"]; err != nil {
		return err
	}
	r.assigns[row.TenantID+"|"+row.AgentID] = *row
	return nil
}

func (r *fakeRepo) DeleteAssignment(_ context.Context, tenantID, agentID string) (int64, error) {
	if err := r.fail["DeleteAssignment"]; err != nil {
		return 0, err
	}
	if _, ok := r.assigns[tenantID+"|"+agentID]; !ok {
		return 0, nil
	}
	delete(r.assigns, tenantID+"|"+agentID)
	return 1, nil
}

func testMasterKeys(t *testing.T) *MasterKeys {
	t.Helper()
	keys, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(9)}), noFile)
	require.NoError(t, err)
	return keys
}

var testProviders = []Provider{
	{ID: "ai", Label: "AI", Fields: []Field{{Name: "base_url", Label: "Base URL"}, {Name: "api_key", Label: "API key", Secret: true}, {Name: "org", Label: "Organization", Optional: true}}},
	{ID: "canlii", Label: "CanLII", Fields: []Field{{Name: "key", Label: "Key", Secret: true}}},
}

func newTestService(t *testing.T) (*Service, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewServiceWithRepository(repo, testMasterKeys(t)).WithProviders(func(context.Context, string) ([]Provider, error) {
		return testProviders, nil
	})
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	return svc, repo
}

const longSecret = "sk-live-abcdefghijklmnop"

func configureAI(t *testing.T, svc *Service) {
	t.Helper()
	require.NoError(t, svc.Put(context.Background(), "tenant-1", "admin-1", "ai", map[string]string{"base_url": " https://llm.example ", "api_key": longSecret}))
	require.NoError(t, svc.Acknowledge(context.Background(), "tenant-1", "admin-1", "ai"))
}

func TestNewService(t *testing.T) {
	require.False(t, NewService(nil, nil).Configured())

	original := newGormDBFromPool
	t.Cleanup(func() { newGormDBFromPool = original })
	newGormDBFromPool = func(context.Context, *pgxpool.Pool) (*gorm.DB, error) { return &gorm.DB{}, nil }
	svc := NewService(new(pgxpool.Pool), testMasterKeys(t))
	require.True(t, svc.Configured())
	providers, err := svc.Providers(context.Background(), "tenant-1")
	require.NoError(t, err)
	require.Equal(t, ProviderAI, providers[0].ID)

	newGormDBFromPool = func(context.Context, *pgxpool.Pool) (*gorm.DB, error) { return nil, errBoom }
	require.Panics(t, func() { NewService(new(pgxpool.Pool), nil) })
}

func TestServiceNotConfigured(t *testing.T) {
	var nilService *Service
	require.False(t, nilService.Configured())
	svc := NewServiceWithRepository(newFakeRepo(), nil)
	ctx := context.Background()
	_, err := svc.List(ctx, "tenant-1")
	require.ErrorIs(t, err, ErrNotConfigured)
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "ai", nil), ErrNotConfigured)
	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "ai"), ErrNotConfigured)
	require.ErrorIs(t, svc.Acknowledge(ctx, "tenant-1", "", "ai"), ErrNotConfigured)
	require.ErrorIs(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "ai"), ErrNotConfigured)
	_, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai"})
	require.ErrorIs(t, err, ErrNotConfigured)
	_, _, err = svc.Seal(ctx, "tenant-1", "p", "v")
	require.ErrorIs(t, err, ErrNotConfigured)
	_, err = svc.Open(ctx, "tenant-1", "p", nil, nil)
	require.ErrorIs(t, err, ErrNotConfigured)
	_, err = svc.Rewrap(ctx)
	require.ErrorIs(t, err, ErrNotConfigured)
}

func TestCoreProviders(t *testing.T) {
	providers, err := CoreProviders(context.Background(), "tenant-1")
	require.NoError(t, err)
	require.Len(t, providers, 1)
	require.Equal(t, []string{FieldBaseURL, FieldModel, FieldAPIKey}, []string{providers[0].Fields[0].Name, providers[0].Fields[1].Name, providers[0].Fields[2].Name})
	require.True(t, providers[0].Fields[2].Secret)
}

func TestPutListAndResolve(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()

	statuses, err := svc.List(ctx, "tenant-1")
	require.NoError(t, err)
	require.Len(t, statuses, 2)
	require.False(t, statuses[0].Configured)

	configureAI(t, svc)
	for _, row := range repo.creds {
		require.NotContains(t, string(row.Ciphertext), longSecret)
		require.NotContains(t, string(row.Ciphertext), "llm.example")
	}

	statuses, err = svc.List(ctx, "tenant-1")
	require.NoError(t, err)
	ai := statuses[0]
	require.True(t, ai.Available)
	require.True(t, ai.Configured)
	require.Equal(t, "admin-1", ai.Acknowledgement.AcknowledgedBy)
	require.Equal(t, "https://llm.example", ai.Fields[0].Value)
	require.Empty(t, ai.Fields[0].Last4)
	require.Equal(t, "mnop", ai.Fields[1].Last4)
	require.Empty(t, ai.Fields[1].Value)
	require.Equal(t, "admin-1", *ai.Fields[1].UpdatedBy)
	require.False(t, ai.Fields[2].Configured)
	require.NotContains(t, mustJSONString(t, statuses), longSecret)

	values, err := svc.Resolve(ctx, Call{TenantID: "tenant-1", UserID: "user-1", Provider: "ai", Feature: "chat"})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"base_url": "https://llm.example", "api_key": longSecret}, values)
	require.Len(t, repo.audits, 1)
	require.Equal(t, OutcomeReleased, repo.audits[0].Outcome)
	require.Equal(t, "chat", repo.audits[0].Feature)
	require.Equal(t, "user-1", *repo.audits[0].UserID)

	// Replacing one field keeps the others; the optional field can be added later.
	require.NoError(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"org": "acme"}))
	values, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai", Feature: "chat"})
	require.NoError(t, err)
	require.Equal(t, "acme", values["org"])
	require.Nil(t, repo.audits[1].UserID)
	require.Nil(t, repo.creds["tenant-1|ai|org"].UpdatedBy)
}

func TestListReportsOrphanedProvidersAndAcknowledgementWithoutUser(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	configureAI(t, svc)
	repo.creds["tenant-1|removed-plugin|token"] = models.TenantCredential{TenantID: "tenant-1", Provider: "removed-plugin", Field: "token", Last4: "abcd"}
	repo.creds["tenant-1|removed-plugin|alpha"] = models.TenantCredential{TenantID: "tenant-1", Provider: "removed-plugin", Field: "alpha"}
	repo.creds["tenant-1|another-plugin|token"] = models.TenantCredential{TenantID: "tenant-1", Provider: "another-plugin", Field: "token"}
	repo.acks["tenant-1|canlii"] = models.TenantProviderAcknowledgement{TenantID: "tenant-1", Provider: "canlii"}

	statuses, err := svc.List(ctx, "tenant-1")
	require.NoError(t, err)
	require.Len(t, statuses, 4)
	require.Equal(t, "", statuses[1].Acknowledgement.AcknowledgedBy)
	require.Equal(t, "another-plugin", statuses[2].ID)
	orphan := statuses[3]
	require.Equal(t, "removed-plugin", orphan.ID)
	require.False(t, orphan.Available)
	require.False(t, orphan.Configured)
	require.Equal(t, []string{"alpha", "token"}, []string{orphan.Fields[0].Name, orphan.Fields[1].Name})
	require.Equal(t, "abcd", orphan.Fields[1].Last4)
}

func TestListErrors(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	configureAI(t, svc)

	for _, method := range []string{"ListCredentials", "ListAcknowledgements", "GetDataKey"} {
		repo.fail[method] = errBoom
		_, err := svc.List(ctx, "tenant-1")
		require.ErrorIs(t, err, errBoom, method)
		delete(repo.fail, method)
	}

	row := repo.creds["tenant-1|ai|base_url"]
	row.Ciphertext = []byte("tampered")
	repo.creds["tenant-1|ai|base_url"] = row
	_, err := svc.List(ctx, "tenant-1")
	require.ErrorContains(t, err, "decrypt credential")

	svc.providers = func(context.Context, string) ([]Provider, error) { return nil, errBoom }
	_, err = svc.List(ctx, "tenant-1")
	require.ErrorIs(t, err, errBoom)
}

func TestPutValidation(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	var validation *ValidationError

	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "nope", map[string]string{"x": "y"}), ErrUnknownProvider)
	require.ErrorAs(t, svc.Put(ctx, "tenant-1", "", "ai", nil), &validation)
	require.Equal(t, "no values to save", validation.Error())
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"bogus": "y"}), `unknown field "bogus"`)
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"api_key": "  "}), "API key is empty")
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"api_key": strings.Repeat("k", MaxValueLength+1)}), "API key is too long")
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"api_key": longSecret}), "Base URL is required")

	repo.fail["ListCredentials"] = errBoom
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "canlii", map[string]string{"key": "short"}), errBoom)
	delete(repo.fail, "ListCredentials")

	repo.fail["UpsertCredentials"] = errBoom
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "canlii", map[string]string{"key": "short"}), errBoom)
	delete(repo.fail, "UpsertCredentials")

	require.NoError(t, svc.Put(ctx, "tenant-1", "", "canlii", map[string]string{"key": "short"}))
	require.Empty(t, repo.creds["tenant-1|canlii|key"].Last4, "short secrets reveal nothing")
}

func TestPutDataKeyAndSealFailures(t *testing.T) {
	ctx := context.Background()
	values := func() map[string]string { return map[string]string{"key": longSecret} }

	svc, repo := newTestService(t)
	repo.fail["CreateDataKey"] = errBoom
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), errBoom)

	svc, repo = newTestService(t)
	repo.fail["GetDataKey"] = errBoom
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), errBoom)

	svc, repo = newTestService(t)
	repo.secondGetFails = true
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), errBoom)

	svc, _ = newTestService(t)
	svc.keys = &MasterKeys{current: 2, keys: map[int][]byte{1: bytes.Repeat([]byte{1}, keySize)}}
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), "version 2")

	svc, _ = newTestService(t)
	useRandReader(t, failingReader{})
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), "generate key")

	// With a data key already present, a nonce failure surfaces from sealing the value.
	svc, _ = newTestService(t)
	useRandReader(t, &limitedReader{remaining: keySize + 12})
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "canlii", values()), "generate nonce")
}

// limitedReader serves random-looking bytes until it runs out, then fails.
type limitedReader struct{ remaining int }

func (r *limitedReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := min(len(p), r.remaining)
	for i := range n {
		p[i] = byte(i + r.remaining)
	}
	r.remaining -= n
	return n, nil
}

func TestDeleteAndAcknowledgement(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	configureAI(t, svc)

	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "canlii"), ErrNotFound)
	repo.fail["DeleteProvider"] = errBoom
	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "ai"), errBoom)
	delete(repo.fail, "DeleteProvider")
	require.NoError(t, svc.Delete(ctx, "tenant-1", "ai"))
	require.Empty(t, repo.creds)

	require.ErrorIs(t, svc.Acknowledge(ctx, "tenant-1", "", "nope"), ErrUnknownProvider)
	require.NoError(t, svc.Acknowledge(ctx, "tenant-1", "", "canlii"))
	require.Nil(t, repo.acks["tenant-1|canlii"].AcknowledgedBy)

	require.NoError(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "canlii"))
	require.ErrorIs(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "canlii"), ErrNotFound)
	repo.fail["DeleteAcknowledgement"] = errBoom
	require.ErrorIs(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "ai"), errBoom)
}

func TestResolveRefusals(t *testing.T) {
	ctx := context.Background()
	call := Call{TenantID: "tenant-1", Provider: "ai", Feature: "chat"}

	svc, repo := newTestService(t)
	_, err := svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "nope"})
	require.ErrorIs(t, err, ErrUnknownProvider)
	require.Empty(t, repo.audits, "unknown providers are not outbound calls")

	_, err = svc.Resolve(ctx, call)
	require.ErrorIs(t, err, ErrProviderNotConfigured)
	require.Equal(t, OutcomeRefused, repo.audits[0].Outcome)

	require.NoError(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"base_url": "https://llm.example", "api_key": longSecret}))
	_, err = svc.Resolve(ctx, call)
	require.ErrorIs(t, err, ErrNotAcknowledged)

	require.NoError(t, svc.Acknowledge(ctx, "tenant-1", "", "ai"))
	for _, method := range []string{"ListAcknowledgements", "ListCredentials", "GetDataKey"} {
		repo.fail[method] = errBoom
		_, err = svc.Resolve(ctx, call)
		require.ErrorIs(t, err, errBoom, method)
		delete(repo.fail, method)
	}

	repo.fail["InsertCallAudit"] = errBoom
	_, err = svc.Resolve(ctx, call)
	require.ErrorIs(t, err, errBoom)
	delete(repo.fail, "InsertCallAudit")

	row := repo.creds["tenant-1|ai|api_key"]
	row.Ciphertext = []byte("tampered")
	repo.creds["tenant-1|ai|api_key"] = row
	_, err = svc.Resolve(ctx, call)
	require.ErrorContains(t, err, "decrypt credential")

	// A data key for another tenant cannot open this tenant's rows.
	other, otherRepo := newTestService(t)
	otherRepo.creds = repo.creds
	otherRepo.acks = map[string]models.TenantProviderAcknowledgement{"tenant-2|ai": {TenantID: "tenant-2", Provider: "ai"}}
	for key, cred := range repo.creds {
		cred.TenantID = "tenant-2"
		otherRepo.creds[strings.Replace(key, "tenant-1", "tenant-2", 1)] = cred
	}
	otherRepo.dataKeys["tenant-2"] = repo.dataKeys["tenant-1"]
	_, err = other.Resolve(ctx, Call{TenantID: "tenant-2", Provider: "ai"})
	require.ErrorContains(t, err, "authentication failed")

	// A missing data key reads as not configured.
	svc, repo = newTestService(t)
	repo.creds["tenant-1|canlii|key"] = models.TenantCredential{TenantID: "tenant-1", Provider: "canlii", Field: "key"}
	repo.acks["tenant-1|canlii"] = models.TenantProviderAcknowledgement{TenantID: "tenant-1", Provider: "canlii"}
	_, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "canlii"})
	require.ErrorIs(t, err, ErrProviderNotConfigured)
}

func TestSealAndOpenForOtherFeatures(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	ciphertext, nonce, err := svc.Seal(ctx, "tenant-1", "webhook:1", "whsec")
	require.NoError(t, err)
	plaintext, err := svc.Open(ctx, "tenant-1", "webhook:1", ciphertext, nonce)
	require.NoError(t, err)
	require.Equal(t, "whsec", plaintext)
	_, err = svc.Open(ctx, "tenant-1", "webhook:2", ciphertext, nonce)
	require.Error(t, err)

	repo.fail["GetDataKey"] = errBoom
	_, _, err = svc.Seal(ctx, "tenant-1", "webhook:1", "whsec")
	require.ErrorIs(t, err, errBoom)
	_, err = svc.Open(ctx, "tenant-1", "webhook:1", ciphertext, nonce)
	require.ErrorIs(t, err, errBoom)
}

func TestRewrap(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	configureAI(t, svc)
	require.NoError(t, svc.Put(ctx, "tenant-2", "", "canlii", map[string]string{"key": longSecret}))
	repo.acks["tenant-2|canlii"] = models.TenantProviderAcknowledgement{TenantID: "tenant-2", Provider: "canlii"}
	before := repo.creds["tenant-1|ai|api_key"]

	changed, err := svc.Rewrap(ctx)
	require.NoError(t, err)
	require.Zero(t, changed, "keys already on the current version are left alone")

	rotated, err := LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(10), EnvMasterKeyVersion: "2", EnvMasterKeyPrevious: testKey(9)}), noFile)
	require.NoError(t, err)
	svc.keys = rotated
	changed, err = svc.Rewrap(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, changed)
	require.Equal(t, 2, repo.dataKeys["tenant-1"].MasterKeyVersion)
	require.Equal(t, before, repo.creds["tenant-1|ai|api_key"], "stored values are untouched")

	// After the old key is retired, values still open.
	svc.keys, err = LoadMasterKeys(envOf(map[string]string{EnvMasterKey: testKey(10), EnvMasterKeyVersion: "2"}), noFile)
	require.NoError(t, err)
	values, err := svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai"})
	require.NoError(t, err)
	require.Equal(t, longSecret, values["api_key"])
}

func TestRewrapErrors(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	configureAI(t, svc)

	repo.fail["ListDataKeys"] = errBoom
	_, err := svc.Rewrap(ctx)
	require.ErrorIs(t, err, errBoom)
	delete(repo.fail, "ListDataKeys")

	// Version 1 keys cannot be unwrapped when only version 3 is configured.
	svc.keys = &MasterKeys{current: 3, keys: map[int][]byte{3: bytes.Repeat([]byte{3}, keySize)}}
	_, err = svc.Rewrap(ctx)
	require.ErrorContains(t, err, "tenant tenant-1")

	// The current version is missing, so wrapping fails.
	svc.keys = &MasterKeys{current: 3, keys: map[int][]byte{1: bytes.Repeat([]byte{9}, keySize)}}
	_, err = svc.Rewrap(ctx)
	require.ErrorContains(t, err, "version 3")

	svc.keys = &MasterKeys{current: 2, keys: map[int][]byte{1: bytes.Repeat([]byte{9}, keySize), 2: bytes.Repeat([]byte{2}, keySize)}}
	repo.fail["UpdateDataKey"] = errBoom
	_, err = svc.Rewrap(ctx)
	require.ErrorIs(t, err, errBoom)
}

func mustJSONString(t *testing.T, value any) string {
	t.Helper()
	var buf strings.Builder
	for _, status := range value.([]ProviderStatus) {
		for _, field := range status.Fields {
			buf.WriteString(field.Value + field.Last4)
		}
	}
	return buf.String()
}

func TestProviderSourceAndWrapFailures(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	svc.providers = func(context.Context, string) ([]Provider, error) { return nil, errBoom }
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "ai", map[string]string{"x": "y"}), errBoom)

	svc, _ = newTestService(t)
	useRandReader(t, &limitedReader{remaining: keySize})
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "canlii", map[string]string{"key": longSecret}), "generate nonce")
}

func configureNamedAI(t *testing.T, svc *Service, id string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, svc.Put(ctx, "tenant-1", "admin-1", id, map[string]string{"label": "Second", "base_url": "https://second.example", "model": "m-1", "api_key": longSecret}))
	require.NoError(t, svc.Acknowledge(ctx, "tenant-1", "admin-1", id))
}

func TestIsAIProvider(t *testing.T) {
	require.True(t, IsAIProvider("ai"))
	require.True(t, IsAIProvider("ai.second"))
	require.True(t, IsAIProvider("ai.a-1"))
	require.False(t, IsAIProvider("ai."))
	require.False(t, IsAIProvider("ai.Second"))
	require.False(t, IsAIProvider("ai.-x"))
	require.True(t, IsAIProvider("ai."+strings.Repeat("a", 32)))
	require.False(t, IsAIProvider("ai."+strings.Repeat("a", 33)))
	require.False(t, IsAIProvider("canlii"))
}

func TestNamedAIProviderLifecycle(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	configureAI(t, svc)
	configureNamedAI(t, svc, "ai.second")

	statuses, err := svc.List(ctx, "tenant-1")
	require.NoError(t, err)
	var second *ProviderStatus
	for i := range statuses {
		if statuses[i].ID == "ai.second" {
			second = &statuses[i]
		}
	}
	require.NotNil(t, second)
	require.True(t, second.Available)
	require.True(t, second.Configured)
	require.Equal(t, "Second", second.Label)
	require.Equal(t, "admin-1", second.Acknowledgement.AcknowledgedBy)
	require.NotContains(t, mustJSONString(t, statuses), longSecret)

	// The second entry needs its own acknowledgement: withdrawing the first's does not affect it.
	require.NoError(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "ai"))
	values, err := svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai.second", Feature: "chat:finance"})
	require.NoError(t, err)
	require.Equal(t, longSecret, values["api_key"])
	_, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai", Feature: "chat:finance"})
	require.ErrorIs(t, err, ErrNotAcknowledged)
	require.NoError(t, svc.WithdrawAcknowledgement(ctx, "tenant-1", "ai.second"))
	_, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai.second", Feature: "chat:finance"})
	require.ErrorIs(t, err, ErrNotAcknowledged)
	require.Len(t, repo.audits, 3)

	// Named entries cannot be created without a label or endpoint, and invalid slugs are unknown.
	require.ErrorContains(t, svc.Put(ctx, "tenant-1", "", "ai.third", map[string]string{"base_url": "https://x.example", "api_key": longSecret}), "Label is required")
	require.ErrorIs(t, svc.Put(ctx, "tenant-1", "", "ai.Bad_Slug", map[string]string{"label": "x"}), ErrUnknownProvider)
	require.ErrorIs(t, svc.Acknowledge(ctx, "tenant-1", "", "ai.-bad"), ErrUnknownProvider)
	_, err = svc.Resolve(ctx, Call{TenantID: "tenant-1", Provider: "ai.", Feature: "chat"})
	require.ErrorIs(t, err, ErrUnknownProvider)
}

func TestNamedAIProviderRequiresKeyWhenChangingEndpoint(t *testing.T) {
	svc, _ := newTestService(t)
	configureNamedAI(t, svc, "ai.second")
	require.ErrorContains(t, svc.Put(context.Background(), "tenant-1", "", "ai.second", map[string]string{"base_url": "https://other.example"}), "API key")
}

func TestAssignments(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	configureAI(t, svc)
	configureNamedAI(t, svc, "ai.second")

	_, err := svc.Assignment(ctx, "tenant-1", "finance")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, svc.Assign(ctx, "tenant-1", "admin-1", "finance", "ai", "  gpt-a  "))
	require.NoError(t, svc.Assign(ctx, "tenant-1", "admin-1", "matter", "ai.second", "m-2"))
	got, err := svc.Assignment(ctx, "tenant-1", "finance")
	require.NoError(t, err)
	require.Equal(t, "gpt-a", got.Model)
	rows, err := svc.Assignments(ctx, "tenant-1")
	require.NoError(t, err)
	require.Len(t, rows, 2)

	// Only configured AI entries can be assigned, and the model must be a sane name.
	require.Error(t, svc.Assign(ctx, "tenant-1", "", "finance", "canlii", "m"))
	require.Error(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai.missing", "m"))
	require.Error(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai", "   "))
	require.Error(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai", strings.Repeat("m", MaxModelLength+1)))
	require.Error(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai", "bad\x00model"))
	var validation *ValidationError
	require.ErrorAs(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai", ""), &validation)

	// A provider cannot be deleted while an agent uses it.
	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "ai.second"), ErrProviderAssigned)
	require.NoError(t, svc.Unassign(ctx, "tenant-1", "matter"))
	require.ErrorIs(t, svc.Unassign(ctx, "tenant-1", "matter"), ErrNotFound)
	require.NoError(t, svc.Delete(ctx, "tenant-1", "ai.second"))
	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "ai.second"), ErrNotFound)

	// Assignments are scoped to the tenant.
	_, err = svc.Assignment(ctx, "tenant-2", "finance")
	require.ErrorIs(t, err, ErrNotFound)
	_ = repo
}

func TestAssignmentErrors(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	configureAI(t, svc)
	repo.fail["ListAssignments"] = errBoom
	require.ErrorIs(t, svc.Delete(ctx, "tenant-1", "ai"), errBoom)
	repo.fail["ListAssignments"] = nil
	repo.fail["UpsertAssignment"] = errBoom
	require.ErrorIs(t, svc.Assign(ctx, "tenant-1", "", "finance", "ai", "m"), errBoom)
	repo.fail["UpsertAssignment"] = nil
	repo.fail["DeleteAssignment"] = errBoom
	require.ErrorIs(t, svc.Unassign(ctx, "tenant-1", "finance"), errBoom)
	repo.fail["DeleteAssignment"] = nil
	repo.fail["GetAssignment"] = errBoom
	_, err := svc.Assignment(ctx, "tenant-1", "finance")
	require.ErrorIs(t, err, errBoom)

	unconfigured := NewServiceWithRepository(newFakeRepo(), nil)
	require.ErrorIs(t, unconfigured.Assign(ctx, "t", "", "a", "ai", "m"), ErrNotConfigured)
	_, err = unconfigured.Assignments(ctx, "t")
	require.ErrorIs(t, err, ErrNotConfigured)
	_, err = unconfigured.Assignment(ctx, "t", "a")
	require.ErrorIs(t, err, ErrNotConfigured)
	require.ErrorIs(t, unconfigured.Unassign(ctx, "t", "a"), ErrNotConfigured)
}

func (r *fakeRepo) LockProvider(context.Context, string, string) error { return r.fail["LockProvider"] }
