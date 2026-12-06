package tasks

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStarterCatalog(t *testing.T) {
	list := Starters()
	require.Len(t, list, 8, "seven templates plus the blank board")
	keys := map[string]bool{}
	for _, s := range list {
		assert.False(t, keys[s.Key], "duplicate key %s", s.Key)
		keys[s.Key] = true
		assert.Positive(t, s.Version, s.Key)
		assert.NotEmpty(t, s.Tasks, s.Key)
		assert.GreaterOrEqual(t, len(s.Stages), 2, s.Key)
		for _, task := range s.Tasks {
			assert.True(t, slices.Contains(s.Stages, task.Stage), "%s: task %q in unknown stage %q", s.Key, task.Title, task.Stage)
			assert.NotEmpty(t, task.Title, s.Key)
		}
		for _, a := range s.PracticeAreas {
			assert.Regexp(t, `^[0-9]{2}$`, a, s.Key)
		}
	}
}
