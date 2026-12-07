package tenant

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrPracticeSettings is returned when practice profile settings are invalid.
var ErrPracticeSettings = errors.New("invalid practice settings")

// FirmTypes are the kinds of practice offered during onboarding.
var FirmTypes = []string{"law", "paralegal", "consulting", "other"}

// FirmSizes are the headcount bands offered during onboarding.
var FirmSizes = []string{"solo", "2-5", "6-15", "16+"}

// ClientGroups lists who a firm may serve.
var ClientGroups = []string{"individuals", "businesses", "nonprofits", "government"}

// PracticeArea is one entry in a firm's own numbered list of practice areas.
type PracticeArea struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// DefaultPracticeAreas is the starter list firms pick from and may rename or extend.
var DefaultPracticeAreas = []PracticeArea{
	{"00", "Firm / Internal"},
	{"10", "Corporate & Commercial"},
	{"15", "Employment"},
	{"20", "Dispute Resolution"},
	{"30", "Criminal"},
	{"40", "Family"},
	{"50", "Wills, Estates & Elder Law"},
	{"60", "Administrative & Tribunals"},
	{"70", "Real Estate"},
}

const (
	maxPracticeAreas       = 50
	maxPracticeAreaName    = 60
	maxMatterLabel         = 40
	maxPracticeDescription = 2000
)

var (
	practiceAreaCode = regexp.MustCompile(`^[0-9]{2}$`)
	provinceCode     = regexp.MustCompile(`^[A-Z]{2}$`)
)

// practicePatch returns the practice profile fields set in s, keyed by their JSON names.
// Empty values mean "unchanged" for most fields; matter_label, matter_label_plural, and
// practice_description are cleared when s.ClearPractice lists them.
func practicePatch(s *TenantSettings) map[string]any {
	patch := map[string]any{}
	// Fields where empty = unchanged.
	for key, value := range map[string]string{
		"firm_type": s.FirmType, "province": strings.ToUpper(strings.TrimSpace(s.Province)), "firm_size": s.FirmSize,
		"primary_practice_area": s.PrimaryPracticeArea,
	} {
		if value != "" {
			patch[key] = value
		}
	}
	// Three clearable text fields: set when non-empty, cleared when explicitly sent as "".
	clearSet := map[string]bool{}
	for _, k := range s.ClearPractice {
		clearSet[k] = true
	}
	for key, value := range map[string]string{
		"matter_label": strings.TrimSpace(s.MatterLabel), "matter_label_plural": strings.TrimSpace(s.MatterLabelPlural),
		"practice_description": strings.TrimSpace(s.PracticeDescription),
	} {
		if value != "" {
			patch[key] = value
		} else if clearSet[key] {
			patch[key] = ""
		}
	}
	if len(s.PracticeAreas) > 0 {
		areas := make([]PracticeArea, len(s.PracticeAreas))
		for i, a := range s.PracticeAreas {
			areas[i] = PracticeArea{Code: strings.TrimSpace(a.Code), Name: strings.TrimSpace(a.Name)}
		}
		patch["practice_areas"] = areas
	}
	if len(s.ClientsServed) > 0 {
		patch["clients_served"] = s.ClientsServed
	}
	return patch
}

// applyPractice merges a practice patch into s and validates the result.
// shortcut: read-validate-write is not locked, so two concurrent saves can leave primary_practice_area outside practice_areas; add a row lock if the wizard ever saves in parallel.
func applyPractice(s *TenantSettings, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return err
	}
	return validatePractice(s)
}

func validatePractice(s *TenantSettings) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrPracticeSettings, fmt.Sprintf(format, args...))
	}
	if s.FirmType != "" && !slices.Contains(FirmTypes, s.FirmType) {
		return bad("firm_type must be one of %s", strings.Join(FirmTypes, ", "))
	}
	if s.FirmSize != "" && !slices.Contains(FirmSizes, s.FirmSize) {
		return bad("firm_size must be one of %s", strings.Join(FirmSizes, ", "))
	}
	if s.Province != "" && !provinceCode.MatchString(s.Province) {
		return bad("province must be a two-letter code")
	}
	for _, c := range s.ClientsServed {
		if !slices.Contains(ClientGroups, c) {
			return bad("clients_served entries must be one of %s", strings.Join(ClientGroups, ", "))
		}
	}
	if len(s.PracticeAreas) > maxPracticeAreas {
		return bad("at most %d practice areas", maxPracticeAreas)
	}
	codes := map[string]bool{}
	for _, a := range s.PracticeAreas {
		if !practiceAreaCode.MatchString(a.Code) {
			return bad("practice area code %q must be two digits", a.Code)
		}
		if codes[a.Code] {
			return bad("practice area code %q is listed twice", a.Code)
		}
		if a.Name == "" || utf8.RuneCountInString(a.Name) > maxPracticeAreaName {
			return bad("practice area %s needs a name of 1 to %d characters", a.Code, maxPracticeAreaName)
		}
		codes[a.Code] = true
	}
	if s.PrimaryPracticeArea != "" && !codes[s.PrimaryPracticeArea] {
		return bad("primary_practice_area must be the code of one of practice_areas")
	}
	if utf8.RuneCountInString(s.MatterLabel) > maxMatterLabel || utf8.RuneCountInString(s.MatterLabelPlural) > maxMatterLabel {
		return bad("matter labels must be at most %d characters", maxMatterLabel)
	}
	if utf8.RuneCountInString(s.PracticeDescription) > maxPracticeDescription {
		return bad("practice_description must be at most %d characters", maxPracticeDescription)
	}
	return nil
}
