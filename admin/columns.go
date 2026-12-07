package admin

import (
	"context"
	"fmt"
	"reflect"

	"github.com/Bokitza/djan-go/models"
	"github.com/Bokitza/djan-go/query"
)

// Column is a calculated list column. value runs once per row of the current page and must not
// query the database: it receives no context. preload names foreign keys (admin.F), or a path
// through them (admin.Through), loaded once for that page before value runs. Read them with FK.Cached.
//
//	admin.Column("Initialled name", func(c *Contributor) any {
//		return c.LastNames + ", " + c.FirstNames
//	})
func Column[T any](label string, value func(*T) any, preload ...Field) ListColumn {
	return plainColumn[T]{label: label, value: value, preload: preload}
}

type plainColumn[T any] struct {
	label   string
	value   func(*T) any
	preload []Field
}

func (c plainColumn[T]) resolveListColumn(info *models.ModelInfo) (column, error) {
	if err := checkColumnModel[T]("Column", c.label, info); err != nil {
		return column{}, err
	}
	if c.value == nil {
		return column{}, fmt.Errorf("Column %q: value is nil", c.label)
	}
	preloads := make([]preloadSpec, 0, len(c.preload))
	for _, field := range c.preload {
		path, final, err := resolveField(info, field)
		if err != nil {
			return column{}, fmt.Errorf("Column %q: %w", c.label, err)
		}
		if final.Kind != models.KindForeignKey && len(path) == 0 {
			return column{}, fmt.Errorf("Column %q: %s is not a foreign key", c.label, final)
		}
		preloads = append(preloads, preloadSpec{path: path, field: final})
	}
	value := c.value
	return column{label: c.label, render: func(ctx context.Context, site *Site, _ *Request, objects []any) ([]cell, error) {
		if err := loadPreloads(ctx, objects, preloads); err != nil {
			return nil, err
		}
		cells := make([]cell, len(objects))
		for index, object := range objects {
			cells[index] = valueCell(site, value(object.(*T)))
		}
		return cells, nil
	}}, nil
}

// PrefetchedColumn is a calculated list column that loads extra data once for the current page.
// prefetch may query. value runs once per row with prefetch's result and must not query.
//
//	admin.PrefetchedColumn("Comments",
//		func(ctx context.Context, posts []*Post) (map[int64]int, error) {
//			return commentCounts(ctx, posts)
//		},
//		func(p *Post, counts map[int64]int) any { return counts[p.ID] },
//	)
func PrefetchedColumn[T any, P any](label string, prefetch func(context.Context, []*T) (P, error), value func(*T, P) any) ListColumn {
	return prefetchedColumn[T, P]{label: label, prefetch: prefetch, value: value}
}

type prefetchedColumn[T any, P any] struct {
	label    string
	prefetch func(context.Context, []*T) (P, error)
	value    func(*T, P) any
}

func (c prefetchedColumn[T, P]) resolveListColumn(info *models.ModelInfo) (column, error) {
	if err := checkColumnModel[T]("PrefetchedColumn", c.label, info); err != nil {
		return column{}, err
	}
	if c.prefetch == nil {
		return column{}, fmt.Errorf("PrefetchedColumn %q: prefetch is nil", c.label)
	}
	if c.value == nil {
		return column{}, fmt.Errorf("PrefetchedColumn %q: value is nil", c.label)
	}
	prefetch, value := c.prefetch, c.value
	return column{label: c.label, render: func(ctx context.Context, site *Site, _ *Request, objects []any) ([]cell, error) {
		rows := make([]*T, len(objects))
		for index, object := range objects {
			rows[index] = object.(*T)
		}
		prepared, err := prefetch(ctx, rows)
		if err != nil {
			return nil, err
		}
		cells := make([]cell, len(rows))
		for index, row := range rows {
			cells[index] = valueCell(site, value(row, prepared))
		}
		return cells, nil
	}}, nil
}

func checkColumnModel[T any](kind, label string, info *models.ModelInfo) error {
	if label == "" {
		return fmt.Errorf("%s: label is empty", kind)
	}
	if info.Type != reflect.TypeFor[T]() {
		return fmt.Errorf("%s %q: %s is not %s", kind, label, reflect.TypeFor[T](), info.Name)
	}
	return nil
}

// preloadSpec is a foreign key, or a path of foreign keys, to load for a calculated column.
type preloadSpec struct {
	path  []*models.Field
	field *models.Field
}

// loadPreloads loads each foreign-key path once for the whole page.
func loadPreloads(ctx context.Context, objects []any, specs []preloadSpec) error {
	for _, spec := range specs {
		owners, err := followPath(ctx, objects, spec.path)
		if err != nil {
			return err
		}
		if spec.field.Kind != models.KindForeignKey {
			continue
		}
		var present []any
		for _, owner := range owners {
			if owner != nil {
				present = append(present, owner)
			}
		}
		if err := query.PreloadRelated(ctx, present, spec.field); err != nil {
			return err
		}
	}
	return nil
}
