package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type recordCreateValues struct {
	UserID      any
	Type        string
	SubType     string
	Amount      any
	Duration    any
	Color       string
	Consistency string
	Temperature any
	Note        string
	Timestamp   string
	FoodUnit    string
}

func (a *App) syncTargetsForNewRecord(
	ctx context.Context,
	tx *sql.Tx,
	sourceBabyID int64,
	recordType string,
) ([]int64, error) {
	settings, err := a.readSyncSettings(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled || !containsString(settings.RecordTypes, recordType) {
		return []int64{}, nil
	}
	targets := make([]int64, 0, len(settings.TargetBabyIDs))
	for _, targetID := range settings.TargetBabyIDs {
		if targetID == sourceBabyID {
			continue
		}
		var exists int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM babies WHERE id = ?", targetID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("check sync target %d: %w", targetID, err)
		}
		targets = append(targets, targetID)
	}
	return targets, nil
}

func insertRecord(ctx context.Context, tx *sql.Tx, babyID int64, values recordCreateValues) (int64, error) {
	result, err := tx.ExecContext(ctx,
		`INSERT INTO records
		 (baby_id, user_id, type, sub_type, amount, duration, color, consistency, temperature, note, timestamp, food_unit)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		babyID, values.UserID, values.Type, values.SubType, values.Amount, values.Duration,
		values.Color, values.Consistency, values.Temperature, values.Note, values.Timestamp, values.FoodUnit,
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (a *App) createRecordSynced(
	ctx context.Context,
	sourceBabyID int64,
	values recordCreateValues,
) (int64, []int64, []int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("begin record create: %w", err)
	}
	defer tx.Rollback()

	sourceRecordID, err := insertRecord(ctx, tx, sourceBabyID, values)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("insert source record: %w", err)
	}
	targets, err := a.syncTargetsForNewRecord(ctx, tx, sourceBabyID, values.Type)
	if err != nil {
		return 0, nil, nil, err
	}
	syncedRecordIDs := make([]int64, 0, len(targets))
	for _, targetID := range targets {
		recordID, err := insertRecord(ctx, tx, targetID, values)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("insert synced record for baby %d: %w", targetID, err)
		}
		syncedRecordIDs = append(syncedRecordIDs, recordID)
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, nil, fmt.Errorf("commit record create: %w", err)
	}
	return sourceRecordID, targets, syncedRecordIDs, nil
}

func (a *App) createVaccineRecordSynced(
	ctx context.Context,
	sourceBabyID int64,
	vaccineName string,
	doseIndex int,
	vaccinatedDate string,
	note string,
) (int64, []int64, []int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("begin vaccine create: %w", err)
	}
	defer tx.Rollback()
	sourceRecordID, targets, syncedRecordIDs, err := a.insertVaccineSyncedTx(
		ctx, tx, sourceBabyID, vaccineName, doseIndex, vaccinatedDate, note,
	)
	if err != nil {
		return 0, nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, nil, fmt.Errorf("commit vaccine create: %w", err)
	}
	return sourceRecordID, targets, syncedRecordIDs, nil
}

func (a *App) insertVaccineSyncedTx(
	ctx context.Context,
	tx *sql.Tx,
	sourceBabyID int64,
	vaccineName string,
	doseIndex int,
	vaccinatedDate string,
	note string,
) (int64, []int64, []int64, error) {
	var existingSourceID int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM vaccine_records
		 WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?`,
		sourceBabyID, vaccineName, doseIndex).Scan(&existingSourceID)
	if err == nil {
		if _, err := tx.ExecContext(ctx,
			`UPDATE vaccine_records SET vaccinated_date = ?, note = ?
			 WHERE id = ? AND baby_id = ?`,
			vaccinatedDate, note, existingSourceID, sourceBabyID); err != nil {
			return 0, nil, nil, fmt.Errorf("update source vaccine: %w", err)
		}
		return existingSourceID, []int64{}, []int64{}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil, fmt.Errorf("query source vaccine: %w", err)
	}

	result, err := tx.ExecContext(ctx,
		`INSERT INTO vaccine_records
		 (baby_id, vaccine_name, dose_index, vaccinated_date, note)
		 VALUES (?, ?, ?, ?, ?)`,
		sourceBabyID, vaccineName, doseIndex, vaccinatedDate, note)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("insert source vaccine: %w", err)
	}
	sourceRecordID, err := result.LastInsertId()
	if err != nil {
		return 0, nil, nil, fmt.Errorf("read source vaccine id: %w", err)
	}
	configuredTargets, err := a.syncTargetsForNewRecord(ctx, tx, sourceBabyID, "vaccine")
	if err != nil {
		return 0, nil, nil, err
	}
	targets := make([]int64, 0, len(configuredTargets))
	syncedRecordIDs := make([]int64, 0, len(configuredTargets))
	for _, targetID := range configuredTargets {
		result, err := tx.ExecContext(ctx,
			`INSERT INTO vaccine_records
			 (baby_id, vaccine_name, dose_index, vaccinated_date, note)
			 VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT(baby_id, vaccine_name, dose_index) DO NOTHING`,
			targetID, vaccineName, doseIndex, vaccinatedDate, note)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("insert synced vaccine for baby %d: %w", targetID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, nil, nil, fmt.Errorf("inspect synced vaccine for baby %d: %w", targetID, err)
		}
		if affected == 0 {
			continue
		}
		recordID, err := result.LastInsertId()
		if err != nil {
			return 0, nil, nil, fmt.Errorf("read synced vaccine id for baby %d: %w", targetID, err)
		}
		targets = append(targets, targetID)
		syncedRecordIDs = append(syncedRecordIDs, recordID)
	}
	return sourceRecordID, targets, syncedRecordIDs, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
