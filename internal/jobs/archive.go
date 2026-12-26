package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"trackshift/internal/storage"
)

// Serialize destructive operations with the output writer. Only journaled files
// of completed jobs can be acted on, never a path supplied in an HTTP body.
func (en *Engine) Manage(ctx context.Context, r Request) error {
	select {
	case en.write <- struct{}{}:
		defer func() { <-en.write }()
	case <-ctx.Done():
		return ctx.Err()
	}
	j, e := en.Get(r.ID)
	if e != nil {
		return e
	}
	if j.State != "completed" || !j.Published {
		return errors.New("Nur veröffentlichte Aufträge")
	}
	selected := []Job{j}
	if r.Action == "deleteBatch" {
		if r.Confirm != j.Batch {
			return errors.New("Stapel nicht bestätigt")
		}
		all, e := en.List()
		if e != nil {
			return e
		}
		selected = nil
		for _, x := range all {
			if x.Batch == j.Batch {
				if x.State != "completed" {
					return errors.New("Stapel ist noch nicht abgeschlossen")
				}
				if x.Published {
					selected = append(selected, x)
				}
			}
		}
	} else if r.Action == "delete" && r.Confirm != j.ID {
		return errors.New("Löschung nicht bestätigt")
	}
	for _, job := range selected {
		for i := range job.Files {
			if r.Action != "deleteBatch" && r.Index != -1 && i != r.Index {
				continue
			}
			f := &job.Files[i]
			if f.Status != "archived" && f.Status != "restoring" {
				continue
			}
			if e = storage.Safe(en.Bounds.Archive, f.Archive); e != nil {
				return e
			}
			root := []string{en.Bounds.A, en.Bounds.B}[i]
			if e = storage.Safe(root, f.Path); e != nil {
				return e
			}
			if e = storage.Check(f.Archive, f.Stored); errors.Is(e, os.ErrNotExist) {
				f.Status = "missing"
				if storage.Check(f.Path, f.Original) == nil {
					f.Status = "restored"
				}
			} else if e != nil {
				return e
			} else {
				switch r.Action {
				case "reconcile":
					continue
				case "restore":
					if e = storage.MkParent(root, f.Path); e != nil {
						return e
					}
					e = storage.Move(ctx, f.Archive, f.Path, f.Stored, func(st storage.Stamp) error {
						f.Original = st
						f.Status = "restoring"
						return en.persist(&job)
					})
					if e != nil {
						return e
					}
					f.Status = "restored"
				case "delete", "deleteBatch":
					if e = storage.Check(job.Target, job.Out); e != nil {
						return fmt.Errorf("Zieldatei fehlt oder wurde geändert %w", e)
					}
					if e = storage.Remove(f.Archive, f.Stored); e != nil {
						return e
					}
					f.Status = "deleted"
				default:
					return errors.New("Unbekannte Archivaktion")
				}
			}
			if e = en.persist(&job); e != nil {
				return e
			}
		}
	}
	return nil
}
