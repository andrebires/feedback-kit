package feedback

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // Registers the JPEG decoder for image.DecodeConfig.
	_ "image/png"  // Registers the PNG decoder for image.DecodeConfig.
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DefaultSchema is the PostgreSQL schema of the Store's tables when Open is
// given none.
const DefaultSchema = "feedback"

// maxList is the most Reports List returns.
const maxList = 500

// migrationsLock is the advisory lock that serializes Migrate.
const migrationsLock = 727302

// schemaName is a schema Open accepts.
var schemaName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,44}$`)

var (
	idPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// refPattern is a reference as Ref makes it, in any case, with or
	// without its FB- prefix.
	refPattern = regexp.MustCompile(`^(?i)(fb-)?([0-9a-f]{6})$`)
)

// sanitize drops what PostgreSQL's errors add to their message, such as the
// failing row (DETAIL), which would show what a person wrote.
func sanitize(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s (SQLSTATE %s)", pe.Message, pe.Code)
	}
	return err
}

// Store keeps Reports and their screenshots in PostgreSQL, in a schema of
// its own so it can share a database with the product's. Create one with
// Open.
type Store struct {
	pool   *pgxpool.Pool
	schema string
}

// ListOptions narrows List.
type ListOptions struct {
	// Status keeps the Reports with it; empty keeps every status.
	Status Status
	// Account keeps the Reports of that Scope.Account; empty keeps every
	// account.
	Account string
	// Limit is how many Reports to return at most: 500 when it is zero,
	// negative or larger.
	Limit int
}

// Open connects to the database at url, with the Store's tables in schema
// (DefaultSchema when empty). Call Migrate before first use, and Close at
// the end. Errors never quote url, which holds a password.
func Open(ctx context.Context, url, schema string) (*Store, error) {
	if schema == "" {
		schema = DefaultSchema
	}
	if !schemaName.MatchString(schema) {
		return nil, fmt.Errorf("schema %q must be at most 45 lower-case letters, digits and _", schema)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// pgx's parse errors can quote the url.
		return nil, errors.New("opening store: invalid database url")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", sanitize(err))
	}
	return &Store{pool: pool, schema: schema}, nil
}

// Schema returns the PostgreSQL schema of the Store's tables.
func (s *Store) Schema() string { return s.schema }

// Close closes every connection.
func (s *Store) Close() { s.pool.Close() }

// Migrate applies the migrations that have not run yet, in one transaction
// under an advisory lock, so concurrent callers wait for each other. It
// creates the schema if it does not exist, and keeps its own record of what
// ran in schema_migrations there. It returns ErrSchemaAhead if the database
// holds migrations this build does not have.
func (s *Store) Migrate(ctx context.Context) error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("listing migrations: %w", err)
	}
	sort.Strings(files)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock lasts until the transaction ends.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationsLock); err != nil {
			return fmt.Errorf("locking migrations: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS `+pgx.Identifier{s.schema}.Sanitize()); err != nil {
			return fmt.Errorf("creating schema: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version int PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return fmt.Errorf("creating schema_migrations: %w", err)
		}
		known := []int32{}
		for _, f := range files {
			name := strings.TrimPrefix(f, "migrations/")
			v, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
			if err != nil {
				return fmt.Errorf("migration %s has no number", name)
			}
			known = append(known, int32(v))
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, v).Scan(&done); err != nil {
				return fmt.Errorf("checking migration %d: %w", v, err)
			}
			if done {
				continue
			}
			sql, err := migrations.ReadFile(f)
			if err != nil {
				return fmt.Errorf("reading %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("applying %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, v); err != nil {
				return fmt.Errorf("recording migration %d: %w", v, err)
			}
		}
		var ahead int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE NOT (version = ANY($1))`, known).Scan(&ahead); err != nil {
			return fmt.Errorf("checking migrations: %w", err)
		}
		if ahead > 0 {
			return ErrSchemaAhead
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrSchemaAhead) {
		return sanitize(err)
	}
	return err
}

const columns = `r.id::text, r.author_email, r.author_name, r.account, r.labels, r.kind, r.message, r.context,
	coalesce(s.content_type, ''), r.status, r.created_at, r.resolved_at`

const from = ` FROM reports r LEFT JOIN screenshots s ON s.report_id = r.id`

func scan(row pgx.Row) (Report, error) {
	var r Report
	var labelsJSON, ctxJSON []byte
	var resolved *time.Time
	if err := row.Scan(&r.ID, &r.Author.Email, &r.Author.Name, &r.Scope.Account, &labelsJSON, &r.Kind, &r.Message, &ctxJSON,
		&r.ScreenshotType, &r.Status, &r.CreatedAt, &resolved); err != nil {
		return Report{}, err
	}
	if err := json.Unmarshal(labelsJSON, &r.Scope.Labels); err != nil {
		return Report{}, errors.New("reading feedback labels")
	}
	if len(r.Scope.Labels) == 0 {
		r.Scope.Labels = nil
	}
	if err := json.Unmarshal(ctxJSON, &r.Context); err != nil {
		return Report{}, errors.New("reading feedback context")
	}
	if resolved != nil {
		r.ResolvedAt = *resolved
	}
	return r, nil
}

// Save stores r as a new Report, open and created at now, and returns it.
// Only Author, Scope, Kind, Message and Context are read. Strings and lists
// are cut to their limits; a Report with an unknown kind, an empty or too
// long message, or no author is ErrInvalid. The caller decides who the
// author is and what Scope and Conversation they may see.
func (s *Store) Save(ctx context.Context, r Report, now time.Time) (Report, error) {
	r.Author.Email = strings.ToLower(strings.TrimSpace(r.Author.Email))
	r.Author.Name = cut(strings.TrimSpace(r.Author.Name), 200)
	r.Message = strings.TrimSpace(r.Message)
	switch {
	case !r.Kind.Valid():
		return Report{}, fmt.Errorf("%w: kind", ErrInvalid)
	case r.Message == "", utf8.RuneCountInString(r.Message) > MaxMessage:
		return Report{}, fmt.Errorf("%w: message", ErrInvalid)
	case r.Author.Email == "", utf8.RuneCountInString(r.Author.Email) > 320:
		return Report{}, fmt.Errorf("%w: author", ErrInvalid)
	}
	r.Scope = r.Scope.clean()
	r.Context = r.Context.clean()
	labelsJSON, err := json.Marshal(nonNil(r.Scope.Labels))
	if err != nil {
		return Report{}, errors.New("saving feedback: encoding labels")
	}
	ctxJSON, err := json.Marshal(r.Context)
	if err != nil {
		return Report{}, errors.New("saving feedback: encoding context")
	}
	err = s.pool.QueryRow(ctx, `INSERT INTO reports (author_email, author_name, account, labels, kind, message, context, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id::text, created_at`,
		r.Author.Email, r.Author.Name, r.Scope.Account, labelsJSON, r.Kind, r.Message, ctxJSON, now).Scan(&r.ID, &r.CreatedAt)
	if err != nil {
		return Report{}, fmt.Errorf("saving feedback: %w", sanitize(err))
	}
	r.Status = StatusOpen
	r.ScreenshotType = ""
	r.ResolvedAt = time.Time{}
	return r, nil
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// Get returns the Report of id, which may also be its reference (Ref) or
// the reference without FB-. A reference two Reports share is ErrNotFound,
// like one no Report has: pass the id then.
func (s *Store) Get(ctx context.Context, id string) (Report, error) {
	var rows pgx.Rows
	var err error
	id = strings.TrimSpace(id)
	switch m := refPattern.FindStringSubmatch(id); {
	case idPattern.MatchString(strings.ToLower(id)):
		rows, err = s.pool.Query(ctx, `SELECT `+columns+from+` WHERE r.id = $1::uuid`, strings.ToLower(id))
	case m != nil:
		rows, err = s.pool.Query(ctx, `SELECT `+columns+from+` WHERE r.id::text LIKE $1 LIMIT 2`, strings.ToLower(m[2])+"%")
	default:
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, fmt.Errorf("reading feedback: %w", sanitize(err))
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Report, error) { return scan(row) })
	if err != nil {
		return Report{}, fmt.Errorf("reading feedback: %w", sanitize(err))
	}
	if len(found) != 1 {
		return Report{}, ErrNotFound
	}
	return found[0], nil
}

// List returns the latest Reports that match o, the newest first.
func (s *Store) List(ctx context.Context, o ListOptions) ([]Report, error) {
	if o.Limit <= 0 || o.Limit > maxList {
		o.Limit = maxList
	}
	rows, err := s.pool.Query(ctx, `SELECT `+columns+from+` WHERE ($1 = '' OR r.status = $1) AND ($2 = '' OR r.account = $2)
		ORDER BY r.created_at DESC, r.id LIMIT $3`, string(o.Status), o.Account, o.Limit)
	if err != nil {
		return nil, fmt.Errorf("listing feedback: %w", sanitize(err))
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Report, error) { return scan(row) })
	if err != nil {
		return nil, fmt.Errorf("listing feedback: %w", sanitize(err))
	}
	return out, nil
}

// Counts returns how many Reports there are of each Status, in account, or
// in every account when it is empty.
func (s *Store) Counts(ctx context.Context, account string) (map[Status]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT status, count(*) FROM reports WHERE $1 = '' OR account = $1 GROUP BY status`, account)
	if err != nil {
		return nil, fmt.Errorf("counting feedback: %w", sanitize(err))
	}
	out := map[Status]int{StatusOpen: 0, StatusResolved: 0}
	var st Status
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&st, &n}, func() error { out[st] = n; return nil }); err != nil {
		return nil, fmt.Errorf("counting feedback: %w", sanitize(err))
	}
	return out, nil
}

// Resolve marks the Report of id resolved at now, or open again when
// resolved is false, and returns it. Resolving a resolved Report keeps its
// first ResolvedAt.
func (s *Store) Resolve(ctx context.Context, id string, resolved bool, now time.Time) (Report, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !idPattern.MatchString(id) {
		return Report{}, ErrNotFound
	}
	status := StatusOpen
	if resolved {
		status = StatusResolved
	}
	r, err := scan(s.pool.QueryRow(ctx, `WITH r AS (
			UPDATE reports SET status = $2::text, resolved_at = CASE WHEN $2::text = 'resolved' THEN coalesce(resolved_at, $3::timestamptz) END
			WHERE id = $1::uuid RETURNING *)
		SELECT `+columns+` FROM r LEFT JOIN screenshots s ON s.report_id = r.id`, id, string(status), now))
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, fmt.Errorf("resolving feedback: %w", sanitize(err))
	}
	return r, nil
}

// screenshotTypes are the images a screenshot may be, as
// http.DetectContentType names them.
var screenshotTypes = map[string]bool{"image/png": true, "image/jpeg": true}

// screenshotFits reports whether data decodes as an image of sane
// dimensions, so nobody's page draws a decompression bomb.
func screenshotFits(data []byte) bool {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= MaxScreenshotSide && cfg.Height <= MaxScreenshotSide &&
		cfg.Width*cfg.Height <= maxScreenshotPixels
}

// PutScreenshot stores data, a PNG or JPEG image of at most MaxScreenshot
// bytes and MaxScreenshotSide pixels a side, as the screenshot of the
// Report of id, replacing any. contentType is image/png or image/jpeg and
// must be what the bytes sniff as (http.DetectContentType). Anything else
// is ErrNotAnImage; a Report that does not exist is ErrNotFound.
func (s *Store) PutScreenshot(ctx context.Context, id string, data []byte, contentType string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	if len(data) == 0 || len(data) > MaxScreenshot || !screenshotTypes[contentType] ||
		http.DetectContentType(data) != contentType || !screenshotFits(data) {
		return ErrNotAnImage
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO screenshots (report_id, content_type, data) VALUES ($1::uuid, $2, $3)
		ON CONFLICT (report_id) DO UPDATE SET content_type = EXCLUDED.content_type, data = EXCLUDED.data, created_at = now()`,
		id, contentType, data)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" { // foreign_key_violation: no such Report.
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("storing feedback screenshot: %w", sanitize(err))
	}
	return nil
}

// Screenshot returns the bytes and content type of the screenshot of the
// Report of id; ErrNotFound when it has none.
func (s *Store) Screenshot(ctx context.Context, id string) ([]byte, string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !idPattern.MatchString(id) {
		return nil, "", ErrNotFound
	}
	var data []byte
	var contentType string
	err := s.pool.QueryRow(ctx, `SELECT data, content_type FROM screenshots WHERE report_id = $1::uuid`, id).Scan(&data, &contentType)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("reading feedback screenshot: %w", sanitize(err))
	}
	return data, contentType, nil
}
