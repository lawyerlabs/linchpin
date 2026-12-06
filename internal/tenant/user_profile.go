package tenant

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrUserProfile is returned when user profile fields are invalid.
var ErrUserProfile = errors.New("invalid user profile")

// LicenseTypes are the licenses a user may hold; "none" covers staff and consultants.
var LicenseTypes = []string{"none", "lawyer", "paralegal"}

var (
	jurisdictionCode = regexp.MustCompile(`^[A-Z]{2,3}$`)
	licenseNumber    = regexp.MustCompile(`^[0-9A-Z-]{1,20}$`)
)

// UpdateUserProfileRequest changes the current user's own profile. Nil fields are left unchanged.
type UpdateUserProfileRequest struct {
	Name          *string `json:"name,omitempty"`
	Phone         *string `json:"phone,omitempty"`
	Jurisdiction  *string `json:"jurisdiction,omitempty"`
	LicenseType   *string `json:"license_type,omitempty"`
	LicenseNumber *string `json:"license_number,omitempty"`
}

// UpdateUserProfile validates and saves the user's name, phone, jurisdiction and license.
func (s *Service) UpdateUserProfile(ctx context.Context, userID string, req *UpdateUserProfileRequest) (*User, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrUserProfile, fmt.Sprintf(format, args...))
	}
	fields := map[string]any{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 255 {
			return nil, bad("name must be 1 to 255 characters")
		}
		fields["name"] = name
	}
	if req.Phone != nil {
		phone := strings.TrimSpace(*req.Phone)
		if utf8.RuneCountInString(phone) > 50 {
			return nil, bad("phone must be at most 50 characters")
		}
		fields["phone"] = phone
	}
	if req.Jurisdiction != nil {
		j := strings.ToUpper(strings.TrimSpace(*req.Jurisdiction))
		if j != "" && !jurisdictionCode.MatchString(j) {
			return nil, bad("jurisdiction must be a two- or three-letter code")
		}
		fields["jurisdiction"] = j
	}
	license := user.LicenseType
	if req.LicenseType != nil {
		license = strings.TrimSpace(*req.LicenseType)
		if !slices.Contains(LicenseTypes, license) {
			return nil, bad("license_type must be one of %s", strings.Join(LicenseTypes, ", "))
		}
		fields["license_type"] = license
	}
	if req.LicenseNumber != nil {
		n := strings.ToUpper(strings.TrimSpace(*req.LicenseNumber))
		if n != "" && !licenseNumber.MatchString(n) {
			return nil, bad("license_number must be up to 20 letters, digits or hyphens")
		}
		fields["license_number"] = n
	}
	if license == "none" || license == "" {
		if n, ok := fields["license_number"]; ok && n != "" {
			return nil, bad("license_number needs a license_type of lawyer or paralegal")
		}
		if user.LicenseNumber != "" {
			fields["license_number"] = ""
		}
	}
	if len(fields) == 0 {
		return user, nil
	}
	if err := s.repo.UpdateUserProfile(ctx, userID, fields, time.Now()); err != nil {
		return nil, err
	}
	return s.repo.GetUserByID(ctx, userID)
}
