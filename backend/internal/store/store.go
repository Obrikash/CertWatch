package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"startup-kursach/backend/internal/domain"
)

type Store struct{ Pool *pgxpool.Pool }

const serviceQuery = `SELECT s.id,s.name,s.host,s.port,s.owner,s.notes,s.created_at,s.updated_at,
 s.archived_at,s.renewal_in_progress,s.renewal_note,s.last_success_at,to_jsonb(c),to_jsonb(k)
 FROM services s LEFT JOIN certificates c ON c.id=s.current_certificate_id
 LEFT JOIN checks k ON k.id=s.last_check_id`

func scanService(row pgx.Row) (domain.Service, error) {
	var s domain.Service
	var cert, check []byte
	err := row.Scan(&s.ID, &s.Name, &s.Host, &s.Port, &s.Owner, &s.Notes, &s.CreatedAt, &s.UpdatedAt, &s.ArchivedAt, &s.RenewalInProgress, &s.RenewalNote, &s.LastSuccessAt, &cert, &check)
	if err != nil {
		return s, translate(err)
	}
	if len(cert) > 0 {
		if err = json.Unmarshal(cert, &s.CurrentCertificate); err != nil {
			return s, err
		}
	}
	if len(check) > 0 {
		if err = json.Unmarshal(check, &s.LastCheck); err != nil {
			return s, err
		}
	}
	s.Evaluate(time.Now().UTC())
	return s, nil
}

func (db *Store) Get(ctx context.Context, id int64) (domain.Service, error) {
	return scanService(db.Pool.QueryRow(ctx, serviceQuery+` WHERE s.id=$1`, id))
}

// The MVP registry contains dozens of services. Filtering and the dashboard use
// the same evaluated snapshot, so expiry thresholds cannot drift between views.
func (db *Store) List(ctx context.Context) ([]domain.Service, error) {
	rows, err := db.Pool.Query(ctx, serviceQuery+` ORDER BY s.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.Service, 0)
	now := time.Now().UTC()
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		s.Evaluate(now)
		items = append(items, s)
	}
	return items, rows.Err()
}

func (db *Store) begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout='2s'`); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func lockService(ctx context.Context, tx pgx.Tx, id int64) (domain.Service, error) {
	return scanService(tx.QueryRow(ctx, serviceQuery+` WHERE s.id=$1 FOR UPDATE OF s`, id))
}

func (db *Store) Create(ctx context.Context, s domain.Service) (domain.Service, error) {
	tx, err := db.begin(ctx)
	if err != nil {
		return s, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO services(name,host,port,owner,notes) VALUES($1,$2,$3,$4,$5) RETURNING id`, s.Name, s.Host, s.Port, s.Owner, s.Notes).Scan(&s.ID)
	if err != nil {
		return s, translate(err)
	}
	if err = event(ctx, tx, s.ID, "created", "", nil, nil); err != nil {
		return s, err
	}
	if err = tx.Commit(ctx); err != nil {
		return s, err
	}
	return db.Get(ctx, s.ID)
}

type Patch struct {
	Name  *string `json:"name"`
	Owner *string `json:"owner"`
	Notes *string `json:"notes"`
}

func (db *Store) Update(ctx context.Context, id int64, p Patch) (domain.Service, error) {
	tx, err := db.begin(ctx)
	if err != nil {
		return domain.Service{}, err
	}
	defer tx.Rollback(ctx)
	s, err := lockService(ctx, tx, id)
	if err != nil {
		return s, err
	}
	if s.ArchivedAt != nil {
		return s, domain.ErrArchived
	}
	if p.Name != nil {
		s.Name = *p.Name
	}
	if p.Owner != nil {
		s.Owner = *p.Owner
	}
	if p.Notes != nil {
		s.Notes = *p.Notes
	}
	if err = domain.ValidateText(s.Name, s.Owner, s.Notes); err != nil {
		return s, &ValidationError{err}
	}
	if _, err = tx.Exec(ctx, `UPDATE services SET name=$2,owner=$3,notes=$4,updated_at=clock_timestamp() WHERE id=$1`, id, s.Name, s.Owner, s.Notes); err != nil {
		return s, err
	}
	if err = event(ctx, tx, id, "updated", "", nil, nil); err != nil {
		return s, err
	}
	if err = tx.Commit(ctx); err != nil {
		return s, err
	}
	return db.Get(ctx, id)
}

type ValidationError struct{ error }

func (db *Store) Archive(ctx context.Context, id int64) (domain.Service, error) {
	tx, err := db.begin(ctx)
	if err != nil {
		return domain.Service{}, err
	}
	defer tx.Rollback(ctx)
	s, err := lockService(ctx, tx, id)
	if err != nil {
		return s, err
	}
	if s.ArchivedAt != nil {
		return s, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE services SET archived_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1`, id); err != nil {
		return s, err
	}
	if err = event(ctx, tx, id, "archived", "", nil, nil); err != nil {
		return s, err
	}
	if err = tx.Commit(ctx); err != nil {
		return s, err
	}
	return db.Get(ctx, id)
}

func (db *Store) StartRenewal(ctx context.Context, id int64, note string) (domain.Service, error) {
	tx, err := db.begin(ctx)
	if err != nil {
		return domain.Service{}, err
	}
	defer tx.Rollback(ctx)
	s, err := lockService(ctx, tx, id)
	if err != nil {
		return s, err
	}
	if s.ArchivedAt != nil {
		return s, domain.ErrArchived
	}
	if s.RenewalInProgress && s.RenewalNote == note {
		return s, nil
	}
	kind := "renewal_started"
	if s.RenewalInProgress {
		kind = "renewal_updated"
	}
	if _, err = tx.Exec(ctx, `UPDATE services SET renewal_in_progress=true,renewal_note=$2,updated_at=clock_timestamp() WHERE id=$1`, id, note); err != nil {
		return s, err
	}
	if err = event(ctx, tx, id, kind, note, nil, nil); err != nil {
		return s, err
	}
	if err = tx.Commit(ctx); err != nil {
		return s, err
	}
	return db.Get(ctx, id)
}

func event(ctx context.Context, tx pgx.Tx, id int64, kind, note string, previous, current *int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO events(service_id,kind,note,previous_certificate_id,certificate_id,created_at) VALUES($1,$2,$3,$4,$5,clock_timestamp())`, id, kind, note, previous, current)
	return err
}

type Probe func(context.Context, string, int) (domain.Certificate, error)

// A per-service row lock serializes probes, renewal edits, and archival. The
// network probe has a bounded timeout supplied by the monitor; no global lock
// is held. This also prevents stale results overwriting newer certificates.
func (db *Store) CheckService(ctx context.Context, id int64, source string, interval time.Duration, probe Probe) error {
	tx, err := db.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	s, err := lockService(ctx, tx, id)
	if err != nil {
		return err
	}
	if s.ArchivedAt != nil {
		return domain.ErrArchived
	}
	if source == "scheduled" && s.LastCheck != nil && time.Since(s.LastCheck.CheckedAt) < interval {
		return nil
	}
	cert, probeErr := probe(ctx, s.Host, s.Port)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	checkedAt := time.Now().UTC()
	var certID *int64
	diagnostic := ""
	if probeErr != nil {
		runes := []rune(probeErr.Error())
		if len(runes) > 1000 {
			runes = runes[:1000]
		}
		diagnostic = string(runes)
		if diagnostic == "" {
			diagnostic = "certificate retrieval failed"
		}
	} else {
		if cert.DNSNames == nil {
			cert.DNSNames = []string{}
		}
		if cert.IPAddresses == nil {
			cert.IPAddresses = []string{}
		}
		var current int64
		err = tx.QueryRow(ctx, `INSERT INTO certificates(service_id,fingerprint_sha256,serial_number,subject,issuer,dns_names,ip_addresses,not_before,not_after,first_seen_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(service_id,fingerprint_sha256) DO UPDATE SET fingerprint_sha256=EXCLUDED.fingerprint_sha256 RETURNING id`, id, cert.Fingerprint, cert.SerialNumber, cert.Subject, cert.Issuer, cert.DNSNames, cert.IPAddresses, cert.NotBefore, cert.NotAfter, checkedAt).Scan(&current)
		if err != nil {
			return err
		}
		certID = &current
		changed := s.CurrentCertificate != nil && s.CurrentCertificate.ID != current
		if s.CurrentCertificate == nil {
			err = event(ctx, tx, id, "certificate_discovered", "", nil, certID)
		} else if changed {
			err = event(ctx, tx, id, "certificate_replaced", s.RenewalNote, &s.CurrentCertificate.ID, certID)
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE services SET current_certificate_id=$2,last_success_at=$3,
 renewal_in_progress=CASE WHEN $4 THEN false ELSE renewal_in_progress END,
 renewal_note=CASE WHEN $4 THEN '' ELSE renewal_note END WHERE id=$1`, id, current, checkedAt, changed); err != nil {
			return err
		}
	}
	var checkID int64
	if err = tx.QueryRow(ctx, `INSERT INTO checks(service_id,certificate_id,checked_at,success,error,source) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, id, certID, checkedAt, probeErr == nil, diagnostic, source).Scan(&checkID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE services SET last_check_id=$2,updated_at=$3 WHERE id=$1`, id, checkID, checkedAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (db *Store) Due(ctx context.Context, interval time.Duration) ([]int64, error) {
	rows, err := db.Pool.Query(ctx, `SELECT s.id FROM services s LEFT JOIN checks k ON k.id=s.last_check_id WHERE s.archived_at IS NULL AND (k.checked_at IS NULL OR k.checked_at <= $1) ORDER BY k.checked_at NULLS FIRST,s.id`, time.Now().UTC().Add(-interval))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func history[T any](ctx context.Context, pool *pgxpool.Pool, query string, id int64, limit, offset int) ([]T, error) {
	rows, err := pool.Query(ctx, query, id, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]T, 0)
	for rows.Next() {
		var raw []byte
		var item T
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (db *Store) Checks(ctx context.Context, id int64, limit, offset int) ([]domain.Check, error) {
	return history[domain.Check](ctx, db.Pool, `SELECT to_jsonb(c) FROM checks c WHERE service_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`, id, limit, offset)
}
func (db *Store) Certificates(ctx context.Context, id int64, limit, offset int) ([]domain.Certificate, error) {
	return history[domain.Certificate](ctx, db.Pool, `SELECT to_jsonb(c) FROM certificates c WHERE service_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`, id, limit, offset)
}
func (db *Store) Events(ctx context.Context, id int64, limit, offset int) ([]domain.Event, error) {
	return history[domain.Event](ctx, db.Pool, `SELECT to_jsonb(e) FROM events e WHERE service_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`, id, limit, offset)
}

func (db *Store) CreateSession(ctx context.Context, tokenHash, credentialHash []byte, expires time.Time) error {
	if _, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`); err != nil {
		return err
	}
	_, err := db.Pool.Exec(ctx, `INSERT INTO sessions(token_hash,credential_hash,expires_at) VALUES($1,$2,$3)`, tokenHash, credentialHash, expires)
	return err
}
func (db *Store) SessionValid(ctx context.Context, tokenHash, credentialHash []byte) (bool, error) {
	var valid bool
	err := db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash=$1 AND credential_hash=$2 AND expires_at>now())`, tokenHash, credentialHash).Scan(&valid)
	return valid, err
}
func (db *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, tokenHash)
	return err
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return domain.ErrDuplicate
		case "55P03":
			return domain.ErrBusy
		}
	}
	return fmt.Errorf("database operation: %w", err)
}
