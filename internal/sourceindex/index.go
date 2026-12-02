package sourceindex

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

const (
	StateReady    = "ready"
	StateBuilding = "building"
	StateFailed   = "failed"

	refreshTimeout   = 120 * time.Second
	refreshRetryWait = 60 * time.Second
	// refreshBatchFiles is how many changed files are committed per transaction during a refresh.
	refreshBatchFiles = 200
	defaultLimit      = 20
	// trigramRunes is the shortest term the FTS5 trigram tokenizer can MATCH.
	trigramRunes = 3
	// shortCJKRunes is a whole CJK word too short for MATCH; it is searched with LIKE instead.
	shortCJKRunes = 2
)

type Options struct {
	MaxFileSizeKB int
	MaxFiles      int
}

type Result struct {
	Hits      []Hit
	TermsUsed int
}

type Hit struct {
	File      string
	StartLine int
	EndLine   int
	Text      string
	Score     float64
}

type State struct {
	Status      string `json:"state"`
	RefreshedAt string `json:"refreshedAt,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Files       int    `json:"files"`
	Chunks      int    `json:"chunks"`
	Truncated   bool   `json:"truncated"`
}

type RefreshStats struct {
	Files       int
	Chunks      int
	Added       int
	Updated     int
	Removed     int
	Truncated   bool
	RefreshedAt string
}

type fileMeta struct {
	Size    int64
	ModTime int64
}

type Index struct {
	path      string
	projectID string
	db        *sql.DB

	writeMu sync.Mutex

	stateMu           sync.Mutex
	refreshRunning    bool
	lastFailureReason string
	lastFailureAt     time.Time
	now               func() time.Time
}

// Open creates or opens the persistent per-project source index under dataDir.
// The project directory is never written to.
func Open(dataDir, projectID string) (*Index, error) {
	indexPath := filepath.Join(dataDir, "source-index", safeIndexName(projectID)+".sqlite")
	return openWithPath(indexPath, projectID)
}

func safeIndexName(projectID string) string {
	var builder strings.Builder
	for _, runeValue := range projectID {
		switch {
		case runeValue >= 'a' && runeValue <= 'z',
			runeValue >= 'A' && runeValue <= 'Z',
			runeValue >= '0' && runeValue <= '9',
			runeValue == '-', runeValue == '_', runeValue == '.':
			builder.WriteRune(runeValue)
		default:
			builder.WriteByte('_')
		}
	}
	if builder.Len() == 0 {
		builder.WriteString("project")
	}
	sum := sha256.Sum256([]byte(projectID))
	return builder.String() + "-" + hex.EncodeToString(sum[:4])
}

func openWithPath(indexPath, projectID string) (*Index, error) {
	if err := os.MkdirAll(filepath.Dir(indexPath), 0o755); err != nil {
		return nil, fmt.Errorf("source index %s: %w", projectID, err)
	}
	index, err := openDatabase(indexPath, projectID)
	if err == nil {
		return index, nil
	}
	// A corrupt index file is removed and rebuilt instead of failing retrieval.
	removeIndexFiles(indexPath)
	index, retryErr := openDatabase(indexPath, projectID)
	if retryErr != nil {
		return nil, fmt.Errorf("source index %s: %w", projectID, retryErr)
	}
	return index, nil
}

func removeIndexFiles(indexPath string) {
	_ = os.Remove(indexPath)
	_ = os.Remove(indexPath + "-wal")
	_ = os.Remove(indexPath + "-shm")
}

func openDatabase(indexPath, projectID string) (*Index, error) {
	db, err := sql.Open("sqlite", indexPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	index := &Index{path: indexPath, projectID: projectID, db: db, now: time.Now}
	if err := index.init(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return index, nil
}

func (i *Index) init() error {
	statements := []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA synchronous=NORMAL`,
		`CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS files(path TEXT PRIMARY KEY, size INTEGER NOT NULL, mod_time INTEGER NOT NULL)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS chunks USING fts5(file UNINDEXED, start_line UNINDEXED, end_line UNINDEXED, text, tokenize='trigram')`,
	}
	for _, statement := range statements {
		if _, err := i.db.Exec(statement); err != nil {
			return err
		}
	}
	var count int
	if err := i.db.QueryRow(`SELECT count(*) FROM chunks`).Scan(&count); err != nil {
		return err
	}
	return nil
}

func (i *Index) Path() string { return i.path }

func (i *Index) Close() error {
	if i == nil || i.db == nil {
		return nil
	}
	return i.db.Close()
}

func (i *Index) Status() State {
	state := State{Status: StateBuilding}
	values := map[string]string{}
	rows, err := i.db.Query(`SELECT key, value FROM meta`)
	if err == nil {
		for rows.Next() {
			var key, value string
			if scanErr := rows.Scan(&key, &value); scanErr == nil {
				values[key] = value
			}
		}
		_ = rows.Close()
	}
	state.Files, _ = strconv.Atoi(values["files"])
	state.Chunks, _ = strconv.Atoi(values["chunks"])
	state.Truncated = values["truncated"] == "1"
	if refreshedAt := values["last_refresh"]; refreshedAt != "" {
		state.Status = StateReady
		state.RefreshedAt = refreshedAt
	}
	i.stateMu.Lock()
	if i.refreshRunning {
		state.Status = StateBuilding
	}
	if i.lastFailureReason != "" {
		state.Status = StateFailed
		state.Reason = i.lastFailureReason
	}
	i.stateMu.Unlock()
	return state
}

func (i *Index) Refresh(ctx context.Context, root string, options Options) (RefreshStats, error) {
	options = normalizeOptions(options)
	i.writeMu.Lock()
	defer i.writeMu.Unlock()

	i.stateMu.Lock()
	i.refreshRunning = true
	i.stateMu.Unlock()
	defer func() {
		i.stateMu.Lock()
		i.refreshRunning = false
		i.stateMu.Unlock()
	}()

	stats, err := i.refreshLocked(ctx, root, options)
	i.stateMu.Lock()
	if err != nil {
		i.lastFailureReason = err.Error()
		i.lastFailureAt = i.now()
	} else {
		i.lastFailureReason = ""
		i.lastFailureAt = time.Time{}
	}
	i.stateMu.Unlock()
	return stats, err
}

func (i *Index) refreshLocked(ctx context.Context, root string, options Options) (RefreshStats, error) {
	files, truncated, err := scanSourceFiles(root, options)
	if err != nil {
		return RefreshStats{}, err
	}
	if err := ctx.Err(); err != nil {
		return RefreshStats{}, err
	}
	existing, err := i.loadFileMeta()
	if err != nil {
		return RefreshStats{}, err
	}

	// Files are written in batches, each in its own transaction, so a build that hits the refresh timeout
	// keeps its progress and the next refresh resumes instead of starting over (unchanged files are skipped).
	deleteChunksBase, err := i.db.PrepareContext(ctx, `DELETE FROM chunks WHERE file = ?`)
	if err != nil {
		return RefreshStats{}, err
	}
	defer deleteChunksBase.Close()
	insertChunkBase, err := i.db.PrepareContext(ctx, `INSERT INTO chunks(file, start_line, end_line, text) VALUES(?, ?, ?, ?)`)
	if err != nil {
		return RefreshStats{}, err
	}
	defer insertChunkBase.Close()

	var tx *sql.Tx
	var deleteChunks, insertChunk *sql.Stmt
	begin := func() error {
		var beginErr error
		if tx, beginErr = i.db.BeginTx(ctx, nil); beginErr != nil {
			return beginErr
		}
		deleteChunks = tx.StmtContext(ctx, deleteChunksBase)
		insertChunk = tx.StmtContext(ctx, insertChunkBase)
		return nil
	}
	if err := begin(); err != nil {
		return RefreshStats{}, err
	}
	defer func() { _ = tx.Rollback() }()

	stats := RefreshStats{Files: len(files), Truncated: truncated}
	seen := make(map[string]bool, len(files))
	pending := 0

	for _, file := range files {
		seen[file.Relative] = true
		previous, existed := existing[file.Relative]
		if existed && previous.Size == file.Size && previous.ModTime == file.ModTime {
			continue
		}
		data, readErr := os.ReadFile(file.Absolute)
		if readErr != nil {
			if os.IsNotExist(readErr) {
				continue
			}
			return RefreshStats{}, readErr
		}
		if err := ctx.Err(); err != nil {
			return RefreshStats{}, err
		}
		if _, err := deleteChunks.ExecContext(ctx, file.Relative); err != nil {
			return RefreshStats{}, err
		}
		for _, chunk := range chunksForFile(file.Relative, data) {
			if _, err := insertChunk.ExecContext(ctx, file.Relative, chunk.StartLine, chunk.EndLine, chunk.Text); err != nil {
				return RefreshStats{}, err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO files(path, size, mod_time) VALUES(?, ?, ?)
			ON CONFLICT(path) DO UPDATE SET size = excluded.size, mod_time = excluded.mod_time
		`, file.Relative, file.Size, file.ModTime); err != nil {
			return RefreshStats{}, err
		}
		if existed {
			stats.Updated++
		} else {
			stats.Added++
		}
		pending++
		if pending >= refreshBatchFiles {
			if err := tx.Commit(); err != nil {
				return RefreshStats{}, err
			}
			pending = 0
			if err := begin(); err != nil {
				return RefreshStats{}, err
			}
		}
	}
	for relative := range existing {
		if seen[relative] {
			continue
		}
		if _, err := deleteChunks.ExecContext(ctx, relative); err != nil {
			return RefreshStats{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE path = ?`, relative); err != nil {
			return RefreshStats{}, err
		}
		stats.Removed++
	}

	var totalChunks int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM chunks`).Scan(&totalChunks); err != nil {
		return RefreshStats{}, err
	}
	stats.Chunks = totalChunks
	stats.RefreshedAt = i.now().UTC().Format(time.RFC3339)
	meta := map[string]string{
		"last_refresh": stats.RefreshedAt,
		"files":        strconv.Itoa(len(files)),
		"chunks":       strconv.Itoa(totalChunks),
		"truncated":    boolValue(truncated),
	}
	for key, value := range meta {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
			return RefreshStats{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return RefreshStats{}, err
	}
	return stats, nil
}

func (i *Index) loadFileMeta() (map[string]fileMeta, error) {
	rows, err := i.db.Query(`SELECT path, size, mod_time FROM files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := map[string]fileMeta{}
	for rows.Next() {
		var path string
		var meta fileMeta
		if err := rows.Scan(&path, &meta.Size, &meta.ModTime); err != nil {
			return nil, err
		}
		files[path] = meta
	}
	return files, rows.Err()
}

// Stale compares file status only; it does not read file contents or write the index.
func (i *Index) Stale(root string, options Options) (bool, error) {
	options = normalizeOptions(options)
	files, _, err := scanSourceFiles(root, options)
	if err != nil {
		return false, err
	}
	existing, err := i.loadFileMeta()
	if err != nil {
		return false, err
	}
	state := i.Status()
	if state.Status != StateReady {
		return true, nil
	}
	if len(files) != len(existing) {
		return true, nil
	}
	for _, file := range files {
		previous, ok := existing[file.Relative]
		if !ok || previous.Size != file.Size || previous.ModTime != file.ModTime {
			return true, nil
		}
	}
	return false, nil
}

// EnsureFresh starts a background refresh when the index is stale and waits at
// most until ctx is done. It never blocks on another running refresh.
func (i *Index) EnsureFresh(ctx context.Context, root string, options Options) (State, error) {
	stale, err := i.Stale(root, options)
	if err != nil {
		return i.Status(), err
	}
	if !stale {
		return i.Status(), nil
	}

	i.stateMu.Lock()
	if i.refreshRunning {
		i.stateMu.Unlock()
		return i.Status(), nil
	}
	if !i.lastFailureAt.IsZero() && i.now().Sub(i.lastFailureAt) < refreshRetryWait {
		i.stateMu.Unlock()
		return i.Status(), nil
	}
	i.refreshRunning = true
	i.stateMu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		refreshCtx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
		defer cancel()
		_, _ = i.Refresh(refreshCtx, root, options)
	}()

	select {
	case <-done:
		return i.Status(), nil
	case <-ctx.Done():
		return i.buildingState(), nil
	}
}

func (i *Index) buildingState() State {
	state := i.Status()
	state.Status = StateBuilding
	state.Reason = ""
	return state
}

func (i *Index) Search(ctx context.Context, query string, limit int) (Result, error) {
	units := searchUnits(query)
	if len(units) == 0 {
		return Result{Hits: []Hit{}}, nil
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("source index %s: %w", i.projectID, err)
	}
	matchUnits, shortUnits := splitShortUnits(units)
	var raw []Hit
	if len(matchUnits) > 0 {
		hits, err := i.matchHits(ctx, matchUnits, limit*4)
		if err != nil {
			return Result{}, fmt.Errorf("source index %s: %w", i.projectID, err)
		}
		raw = hits
	}
	if len(shortUnits) > 0 {
		likeHits, err := i.likeHits(ctx, shortUnits, limit*4)
		if err != nil {
			return Result{}, fmt.Errorf("source index %s: %w", i.projectID, err)
		}
		raw = rankByCoverage(units, raw, likeHits)
	}
	return Result{Hits: mergeOverlappingHits(raw, limit), TermsUsed: len(units)}, nil
}

func (i *Index) matchHits(ctx context.Context, units []string, limit int) ([]Hit, error) {
	rows, err := i.db.QueryContext(ctx, `
		SELECT file, start_line, end_line, text, bm25(chunks) AS rank
		FROM chunks
		WHERE chunks MATCH ?
		ORDER BY rank
		LIMIT ?
	`, buildMatchQuery(units), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []Hit
	for rows.Next() {
		var hit Hit
		var rank float64
		if err := rows.Scan(&hit.File, &hit.StartLine, &hit.EndLine, &hit.Text, &rank); err != nil {
			return nil, err
		}
		hit.Score = -rank
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

// likeHits scans chunks for words the trigram tokenizer cannot MATCH, preferring chunks that contain
// more of them and then more occurrences. The units are CJK-only, so they carry no LIKE wildcards.
func (i *Index) likeHits(ctx context.Context, units []string, limit int) ([]Hit, error) {
	conditions := make([]string, 0, len(units))
	coverage := make([]string, 0, len(units))
	occurrences := make([]string, 0, len(units))
	args := make([]any, 0, len(units)*3+1)
	for _, unit := range units {
		conditions = append(conditions, "text LIKE ?")
		args = append(args, "%"+unit+"%")
	}
	for _, unit := range units {
		coverage = append(coverage, "(instr(text, ?) > 0)")
		args = append(args, unit)
	}
	for _, unit := range units {
		occurrences = append(occurrences, "(length(text) - length(replace(text, ?, '')))")
		args = append(args, unit)
	}
	args = append(args, limit)
	rows, err := i.db.QueryContext(ctx, `
		SELECT file, start_line, end_line, text
		FROM chunks
		WHERE `+strings.Join(conditions, " OR ")+`
		ORDER BY `+strings.Join(coverage, " + ")+` DESC, `+strings.Join(occurrences, " + ")+` DESC, rowid
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []Hit
	for rows.Next() {
		var hit Hit
		if err := rows.Scan(&hit.File, &hit.StartLine, &hit.EndLine, &hit.Text); err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func splitShortUnits(units []string) (match, short []string) {
	for _, unit := range units {
		if len([]rune(unit)) < trigramRunes {
			short = append(short, unit)
			continue
		}
		match = append(match, unit)
	}
	return match, short
}

// rankByCoverage merges MATCH and LIKE candidates and scores each by how many query units it contains.
// Relevance (bm25 plus occurrences of the short units, which bm25 cannot see) is squashed into [0, 1),
// so it only breaks ties between chunks of equal coverage.
func rankByCoverage(units []string, matched, liked []Hit) []Hit {
	_, shortUnits := splitShortUnits(units)
	type chunkKey struct {
		file       string
		start, end int
	}
	merged := make([]Hit, 0, len(matched)+len(liked))
	seen := make(map[chunkKey]bool, len(matched)+len(liked))
	for _, group := range [][]Hit{matched, liked} {
		for _, hit := range group {
			key := chunkKey{hit.File, hit.StartLine, hit.EndLine}
			if seen[key] {
				continue
			}
			seen[key] = true
			text := strings.ToLower(hit.Text)
			covered := 0
			for _, unit := range units {
				if strings.Contains(text, unit) {
					covered++
				}
			}
			relevance := hit.Score
			if relevance < 0 {
				relevance = 0
			}
			for _, unit := range shortUnits {
				relevance += float64(strings.Count(text, unit))
			}
			hit.Score = float64(covered) + relevance/(1+relevance)
			merged = append(merged, hit)
		}
	}
	return merged
}

func mergeOverlappingHits(raw []Hit, limit int) []Hit {
	grouped := map[string][]Hit{}
	order := make([]string, 0, len(raw))
	for _, hit := range raw {
		if _, ok := grouped[hit.File]; !ok {
			order = append(order, hit.File)
		}
		grouped[hit.File] = append(grouped[hit.File], hit)
	}
	merged := make([]Hit, 0, len(raw))
	for _, file := range order {
		hits := grouped[file]
		sort.SliceStable(hits, func(left, right int) bool {
			if hits[left].StartLine != hits[right].StartLine {
				return hits[left].StartLine < hits[right].StartLine
			}
			return hits[left].EndLine < hits[right].EndLine
		})
		current := hits[0]
		for _, next := range hits[1:] {
			if next.StartLine <= current.EndLine {
				current = mergeTwoHits(current, next)
				continue
			}
			merged = append(merged, current)
			current = next
		}
		merged = append(merged, current)
	}
	sort.SliceStable(merged, func(left, right int) bool {
		if merged[left].Score != merged[right].Score {
			return merged[left].Score > merged[right].Score
		}
		if merged[left].File != merged[right].File {
			return merged[left].File < merged[right].File
		}
		return merged[left].StartLine < merged[right].StartLine
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

func mergeTwoHits(current, next Hit) Hit {
	if next.StartLine < current.StartLine {
		current, next = next, current
	}
	lines := strings.Split(next.Text, "\n")
	skip := current.EndLine - next.StartLine + 1
	var rest []string
	if skip < len(lines) {
		rest = lines[skip:]
	}
	text := current.Text
	if len(rest) > 0 {
		text = strings.TrimRight(text, "\n") + "\n" + strings.Join(rest, "\n")
	}
	end := current.EndLine
	if next.EndLine > end {
		end = next.EndLine
	}
	score := current.Score
	if next.Score > score {
		score = next.Score
	}
	return Hit{File: current.File, StartLine: current.StartLine, EndLine: end, Text: text, Score: score}
}

func searchUnits(query string) []string {
	seen := map[string]bool{}
	units := make([]string, 0, 8)
	add := func(unit string, minRunes int) {
		unit = strings.ToLower(strings.TrimSpace(unit))
		if len([]rune(unit)) < minRunes || seen[unit] {
			return
		}
		seen[unit] = true
		units = append(units, unit)
	}
	runes := []rune(query)
	for position := 0; position < len(runes); {
		runeValue := runes[position]
		switch {
		case isCJKRune(runeValue):
			end := position
			for end < len(runes) && isCJKRune(runes[end]) {
				end++
			}
			run := runes[position:end]
			// A two-character CJK word (登录, 调用) is a complete term; longer runs keep the trigram window.
			if len(run) == shortCJKRunes {
				add(string(run), shortCJKRunes)
			}
			for start := 0; start+trigramRunes <= len(run); start++ {
				add(string(run[start:start+trigramRunes]), trigramRunes)
			}
			position = end
		case isWordRune(runeValue):
			end := position
			for end < len(runes) && isWordRune(runes[end]) {
				end++
			}
			token := string(runes[position:end])
			add(token, trigramRunes)
			for _, word := range splitIdentifier(token) {
				add(word, trigramRunes)
			}
			position = end
		default:
			position++
		}
	}
	return units
}

func buildMatchQuery(units []string) string {
	parts := make([]string, 0, len(units))
	for _, unit := range units {
		parts = append(parts, `"`+strings.ReplaceAll(unit, `"`, `""`)+`"`)
	}
	return strings.Join(parts, " OR ")
}

func isCJKRune(runeValue rune) bool {
	return unicode.Is(unicode.Han, runeValue) || unicode.Is(unicode.Hiragana, runeValue) ||
		unicode.Is(unicode.Katakana, runeValue) || unicode.Is(unicode.Hangul, runeValue)
}

func isWordRune(runeValue rune) bool {
	return !isCJKRune(runeValue) && (unicode.IsLetter(runeValue) || unicode.IsDigit(runeValue) || runeValue == '_')
}

func splitIdentifier(token string) []string {
	runes := []rune(token)
	var words []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			words = append(words, strings.ToLower(string(current)))
			current = nil
		}
	}
	for index, runeValue := range runes {
		if runeValue == '_' {
			flush()
			continue
		}
		if len(current) > 0 {
			previous := runes[index-1]
			boundary := false
			switch {
			case unicode.IsUpper(runeValue) && (unicode.IsLower(previous) || unicode.IsDigit(previous)):
				boundary = true
			case unicode.IsUpper(runeValue) && unicode.IsUpper(previous) && index+1 < len(runes) && unicode.IsLower(runes[index+1]):
				boundary = true
			case unicode.IsDigit(runeValue) != unicode.IsDigit(previous):
				boundary = true
			}
			if boundary {
				flush()
			}
		}
		current = append(current, runeValue)
	}
	flush()
	if len(words) < 2 {
		return nil
	}
	return words
}

func boolValue(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

// SearchUnits exposes the same tokenization the raw index uses so other
// lightweight search surfaces (the knowledge map) stay consistent with it.
func SearchUnits(query string) []string {
	return searchUnits(query)
}
