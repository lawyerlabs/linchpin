package tasks

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"

	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

// ErrStarterInstalled is returned when the firm already has a board with the starter's name.
var ErrStarterInstalled = errors.New("a board with this starter's name already exists")

// StarterTask is one task a starter places in a stage.
type StarterTask struct {
	Stage string `json:"stage"`
	Title string `json:"title"`
}

// Starter is a versioned board-and-template definition shipped with the app.
// Installing copies it into the firm, so later edits here never change installed boards.
type Starter struct {
	Key           string        `json:"key"`
	Name          string        `json:"name"`
	Description   string        `json:"description"`
	Version       int           `json:"version"`
	Reviewed      bool          `json:"reviewed"`
	PracticeAreas []string      `json:"practice_areas"`
	Stages        []string      `json:"stages"`
	Tasks         []StarterTask `json:"tasks"`
}

// StarterInstall is what installing a starter created.
type StarterInstall struct {
	Board    Board    `json:"board"`
	Columns  []Column `json:"columns"`
	Template Template `json:"template"`
}

//go:embed starters.json
var startersJSON []byte

var starters = func() []Starter {
	var list []Starter
	if err := json.Unmarshal(startersJSON, &list); err != nil {
		panic(err)
	}
	return list
}()

// Starters lists the shipped starter templates.
func Starters() []Starter { return slices.Clone(starters) }

// InstallStarter creates the starter's board, stage columns (the last one completed)
// and task template in one transaction.
func (r *Repository) InstallStarter(ctx context.Context, s Scope, key string) (StarterInstall, error) {
	i := slices.IndexFunc(starters, func(v Starter) bool { return v.Key == key })
	if i < 0 {
		return StarterInstall{}, gorm.ErrRecordNotFound
	}
	st := starters[i]
	var out StarterInstall
	err := r.manage(ctx, s, func(ctx context.Context) error {
		boards, err := r.table(ctx, s, "task_boards")
		if err != nil {
			return err
		}
		// Serialize installs per firm so two at once cannot both pass the name check.
		if err := database.Session(ctx, r.db).Exec("SELECT pg_advisory_xact_lock(hashtext('starter:' || ?))", s.Tenant).Error; err != nil {
			return err
		}
		var exists bool
		if err := boards.Select("count(*) > 0").Where("tenant_id=? AND name=?", s.Tenant, st.Name).Scan(&exists).Error; err != nil {
			return err
		}
		if exists {
			return ErrStarterInstalled
		}
		// The nested Save* calls re-check membership inside this transaction.
		if out.Board, err = r.SaveBoard(ctx, s, "", st.Name); err != nil {
			return err
		}
		ids := map[string]string{}
		for pos, name := range st.Stages {
			c, err := r.SaveColumn(ctx, s, Column{BoardID: out.Board.ID, Name: name, Position: pos, Completed: pos == len(st.Stages)-1})
			if err != nil {
				return err
			}
			ids[name] = c.ID
			out.Columns = append(out.Columns, c)
		}
		tmpl := Template{BoardID: out.Board.ID, Name: st.Name}
		for _, t := range st.Tasks {
			tmpl.Items = append(tmpl.Items, Item{ColumnID: ids[t.Stage], Title: t.Title})
		}
		out.Template, err = r.SaveTemplate(ctx, s, tmpl)
		return err
	})
	return out, err
}
