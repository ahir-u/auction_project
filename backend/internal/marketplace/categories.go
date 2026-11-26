package marketplace

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Category struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func SeedCategories(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `
		INSERT INTO categories (name, slug) VALUES
			('Books', 'books'), ('Figurines', 'figurines'), ('Board Games', 'boardgames'),
			('Dice', 'dice'), ('Other', 'other')
		ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name
		WHERE categories.name IS DISTINCT FROM EXCLUDED.name`)
	return err
}

func (s *Service) getCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), "SELECT id, name, slug FROM categories ORDER BY id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	categories, err := pgx.AppendRows(make([]Category, 0), rows, pgx.RowToStructByPos[Category])
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, categories)
}
