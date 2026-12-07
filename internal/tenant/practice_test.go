package tenant

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func practiceTenant(repo *MockRepository) {
	s := DefaultSettings()

	repo.AddTestTenant(&Tenant{ID: "t1", Name: "Firm", Slug: "firm", Settings: s})
}

func TestValidatePractice(t *testing.T) {
	areas := DefaultPracticeAreas[:3]
	ok := TenantSettings{FirmType: "paralegal", FirmSize: "solo", Province: "ON", PracticeAreas: areas,
		PrimaryPracticeArea: "10", ClientsServed: []string{"individuals"}, MatterLabel: "File"}
	require.NoError(t, validatePractice(&ok))

	for name, mutate := range map[string]func(*TenantSettings){
		"firm type":       func(s *TenantSettings) { s.FirmType = "bank" },
		"firm size":       func(s *TenantSettings) { s.FirmSize = "huge" },
		"province":        func(s *TenantSettings) { s.Province = "Ontario" },
		"clients":         func(s *TenantSettings) { s.ClientsServed = []string{"aliens"} },
		"code format":     func(s *TenantSettings) { s.PracticeAreas = []PracticeArea{{"1", "X"}} },
		"duplicate code":  func(s *TenantSettings) { s.PracticeAreas = []PracticeArea{{"10", "A"}, {"10", "B"}} },
		"blank name":      func(s *TenantSettings) { s.PracticeAreas = []PracticeArea{{"10", ""}} },
		"primary missing": func(s *TenantSettings) { s.PrimaryPracticeArea = "99" },
		"label length":    func(s *TenantSettings) { s.MatterLabel = string(make([]rune, 41)) },
	} {
		s := ok
		mutate(&s)
		assert.ErrorIs(t, validatePractice(&s), ErrPracticeSettings, name)
	}
}

func TestCreateTenantValidatesPractice(t *testing.T) {
	svc := NewServiceWithRepository(NewMockRepository())
	s := DefaultSettings()
	s.FirmType = "bank"
	_, err := svc.CreateTenant(context.Background(), &CreateTenantRequest{Name: "Firm", Slug: "firm", OwnerID: "u1", Settings: &s})
	assert.ErrorIs(t, err, ErrPracticeSettings)

	s.FirmType, s.Province = "law", "on"
	s.PracticeAreas = []PracticeArea{{"10", "  "}}
	_, err = svc.CreateTenant(context.Background(), &CreateTenantRequest{Name: "Firm", Slug: "firm", OwnerID: "u1", Settings: &s})
	assert.ErrorIs(t, err, ErrPracticeSettings, "blank name after trimming")

	s.PracticeAreas = []PracticeArea{{"10", " Corporate "}}
	got, err := svc.CreateTenant(context.Background(), &CreateTenantRequest{Name: "Firm", Slug: "firm", OwnerID: "u1", Settings: &s})
	require.NoError(t, err)
	assert.Equal(t, "ON", got.Settings.Province)
	assert.Equal(t, "Corporate", got.Settings.PracticeAreas[0].Name)
}

func TestClearablePracticeFields(t *testing.T) {
	repo := NewMockRepository()
	practiceTenant(repo)
	svc := NewServiceWithRepository(repo)

	// set all three
	got, err := svc.UpdatePracticeProfile(context.Background(), "t1", &UpdateTenantRequest{Settings: &TenantSettings{
		MatterLabel: "File", MatterLabelPlural: "Files", PracticeDescription: "Corporate law firm",
	}})
	require.NoError(t, err)
	assert.Equal(t, "File", got.Settings.MatterLabel)
	assert.Equal(t, "Files", got.Settings.MatterLabelPlural)
	assert.Equal(t, "Corporate law firm", got.Settings.PracticeDescription)

	// omit all three: they must stay unchanged
	got, err = svc.UpdatePracticeProfile(context.Background(), "t1", &UpdateTenantRequest{Settings: &TenantSettings{}})
	require.NoError(t, err)
	assert.Equal(t, "File", got.Settings.MatterLabel, "omit keeps value")
	assert.Equal(t, "Files", got.Settings.MatterLabelPlural, "omit keeps value")
	assert.Equal(t, "Corporate law firm", got.Settings.PracticeDescription, "omit keeps value")

	// clear all three by marking them in ClearPractice
	got, err = svc.UpdatePracticeProfile(context.Background(), "t1", &UpdateTenantRequest{Settings: &TenantSettings{
		ClearPractice: []string{"matter_label", "matter_label_plural", "practice_description"},
	}})
	require.NoError(t, err)
	assert.Empty(t, got.Settings.MatterLabel, "explicit clear empties the field")
	assert.Empty(t, got.Settings.MatterLabelPlural, "explicit clear empties the field")
	assert.Empty(t, got.Settings.PracticeDescription, "explicit clear empties the field")
}

func TestEmptyListsLeavePracticeUnchanged(t *testing.T) {
	repo := NewMockRepository()
	practiceTenant(repo)
	svc := NewServiceWithRepository(repo)
	_, err := svc.UpdatePracticeProfile(context.Background(), "t1", &UpdateTenantRequest{Settings: &TenantSettings{
		PracticeAreas: []PracticeArea{{"10", "Corporate"}}, PrimaryPracticeArea: "10", ClientsServed: []string{"businesses"}}})
	require.NoError(t, err)
	got, err := svc.UpdatePracticeProfile(context.Background(), "t1", &UpdateTenantRequest{Settings: &TenantSettings{
		PracticeAreas: []PracticeArea{}, ClientsServed: []string{}}})
	require.NoError(t, err)
	assert.Len(t, got.Settings.PracticeAreas, 1)
	assert.Equal(t, []string{"businesses"}, got.Settings.ClientsServed)
}
