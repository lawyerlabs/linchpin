package contacts

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
)

// SampleTag marks the onboarding sample client and matter. The database refuses
// financial records for a client carrying it.
const SampleTag = "sample"

var ErrInvalidTags = errors.New("tags must be at most 20 labels of 1 to 40 characters")

var ErrReservedTag = errors.New(`the "sample" tag is reserved for the onboarding sample`)

// MergeTags replaces a record's user tags with requested ones. SampleTag is kept
// if present and ignored in the request, so users can neither add nor remove it.
func MergeTags(current []string, requested []string) (pq.StringArray, error) {
	var user []string
	for _, tag := range requested {
		if strings.ToLower(strings.TrimSpace(tag)) != SampleTag {
			user = append(user, tag)
		}
	}
	tags, err := NormalizeTags(user)
	if err != nil {
		return nil, err
	}
	if slices.Contains(current, SampleTag) {
		tags = append(pq.StringArray{SampleTag}, tags...)
		if len(tags) > 20 {
			return nil, ErrInvalidTags
		}
	}
	return tags, nil
}

// NormalizeTags trims, lowercases and de-duplicates user-supplied tags, keeping
// first-seen order. Users cannot set SampleTag; only the sample endpoint does.
func NormalizeTags(tags []string) (pq.StringArray, error) {
	out := pq.StringArray{}
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || utf8.RuneCountInString(tag) > 40 {
			return nil, ErrInvalidTags
		}
		if tag == SampleTag {
			return nil, ErrReservedTag
		}
		if !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	if len(out) > 20 {
		return nil, ErrInvalidTags
	}
	return out, nil
}
