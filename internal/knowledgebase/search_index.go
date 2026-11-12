package knowledgebase

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

type SectionSearchHit struct {
	SectionID string
	Path      string
	Rank      float64
	Snippet   string
}

type SectionSearchIndex struct {
	db *sql.DB
}

func NewSectionSearchIndex(sections []KnowledgeSection) (*SectionSearchIndex, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	index := &SectionSearchIndex{db: db}
	if err := index.init(sections); err != nil {
		_ = db.Close()
		return nil, err
	}
	return index, nil
}

func (i *SectionSearchIndex) Close() error {
	if i == nil || i.db == nil {
		return nil
	}
	return i.db.Close()
}

func (i *SectionSearchIndex) init(sections []KnowledgeSection) error {
	if _, err := i.db.Exec(`CREATE VIRTUAL TABLE kb_sections USING fts5(section_id UNINDEXED, path, title, heading, tags, body, meta)`); err != nil {
		return fmt.Errorf("create fts5 table: %w", err)
	}
	tx, err := i.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO kb_sections(section_id, path, title, heading, tags, body, meta) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, section := range sections {
		if _, err := stmt.Exec(section.ID, section.Path, indexText(section.Title), indexText(section.Heading), indexText(stringsJoin(section.Tags, " ")), indexText(section.Body), indexText(sectionMetaText(section))); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (i *SectionSearchIndex) Search(query string, limit int) ([]SectionSearchHit, error) {
	if limit <= 0 {
		limit = 20
	}
	ftsQuery := buildFTSQuery(query)
	if ftsQuery == "" {
		return []SectionSearchHit{}, nil
	}
	rows, err := i.db.Query(`
		SELECT section_id,
		       path,
		       bm25(kb_sections, 0, 1, 2, 2, 2, 1, 3) AS rank
		FROM kb_sections
		WHERE kb_sections MATCH ?
		ORDER BY rank
		LIMIT ?
	`, ftsQuery, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []SectionSearchHit
	for rows.Next() {
		var hit SectionSearchHit
		if err := rows.Scan(&hit.SectionID, &hit.Path, &hit.Rank); err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].Rank < hits[b].Rank })
	return hits, nil
}

// sectionMetaText gathers the routing metadata that names what a page is about
// (aliases, keywords, symbols) so a query can hit it even when the body says it
// differently. Every section of a document carries it.
func sectionMetaText(section KnowledgeSection) string {
	routing := section.Frontmatter.Routing
	var parts []string
	parts = append(parts, routing.Aliases.Values...)
	parts = append(parts, routing.Aliases.ZH...)
	parts = append(parts, routing.Aliases.EN...)
	for _, pair := range routing.Aliases.Pairs {
		parts = append(parts, pair.ZH, pair.EN)
	}
	parts = append(parts, routing.Keywords.Values...)
	parts = append(parts, routing.Keywords.ZH...)
	parts = append(parts, routing.Keywords.EN...)
	parts = append(parts, section.Frontmatter.Symbols...)
	return strings.Join(parts, " ")
}

func stringsJoin(values []string, sep string) string {
	if len(values) == 0 {
		return ""
	}
	out := values[0]
	for _, value := range values[1:] {
		out += sep + value
	}
	return out
}
