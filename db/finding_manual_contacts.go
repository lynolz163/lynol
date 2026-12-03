package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type FindingManualContact struct {
	Name      string     `json:"name"`
	Email     string     `json:"email"`
	UpdatedAt *time.Time `json:"updated_at"`
}

const findingManualContactQuery = `SELECT COALESCE(c.name,''),COALESCE(c.email,''),c.updated_at
 FROM findings f LEFT JOIN finding_manual_contacts c ON c.finding_id=f.id WHERE f.id=$1`

func (d *DB) GetFindingManualContact(ctx context.Context, id int64) (FindingManualContact, error) {
	var out FindingManualContact
	err := d.QueryRowContext(ctx, findingManualContactQuery, id).Scan(&out.Name, &out.Email, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrFindingNotFound
	}
	return out, err
}

// SetFindingManualContact accepts the normalized fields validated by the HTTP
// boundary. The contact and its audit event commit together, without changing
// the finding or its asset's resolved ownership.
func (d *DB) SetFindingManualContact(ctx context.Context, id int64, name, email string) (FindingManualContact, error) {
	var before FindingManualContact
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return before, err
	}
	defer tx.Rollback()
	if err := LockFindingEvidenceTx(tx, id, nil); err != nil {
		return before, err
	}
	err = tx.QueryRowContext(ctx, findingManualContactQuery, id).Scan(&before.Name, &before.Email, &before.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return before, ErrFindingNotFound
	}
	if err != nil {
		return before, err
	}
	if before.Name == name && before.Email == email {
		return before, nil
	}
	out := FindingManualContact{Name: name, Email: email}
	err = tx.QueryRowContext(ctx, `INSERT INTO finding_manual_contacts(finding_id,name,email,updated_at)
 VALUES($1,$2,$3,clock_timestamp()) ON CONFLICT(finding_id) DO UPDATE
 SET name=EXCLUDED.name,email=EXCLUDED.email,updated_at=EXCLUDED.updated_at RETURNING updated_at`, id, name, email).Scan(&out.UpdatedAt)
	if err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO finding_history(finding_id,kind,actor,occurred_at,metadata)
 VALUES($1,'manual_contact_changed','ARTEX 管理员',$2,
 jsonb_build_object('old_name',$3::text,'name',$4::text,'old_email',$5::text,'email',$6::text))`,
		id, out.UpdatedAt, before.Name, name, before.Email, email)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
