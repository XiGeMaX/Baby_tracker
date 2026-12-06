package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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

type recordSyncMutation int

const (
	recordSyncEdit recordSyncMutation = iota
	recordSyncDelete
)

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

func insertRecord(
	ctx context.Context,
	tx *sql.Tx,
	babyID int64,
	syncGroupID int64,
	values recordCreateValues,
) (int64, error) {
	result, err := tx.ExecContext(ctx,
		`INSERT INTO records
		 (baby_id, sync_group_id, user_id, type, sub_type, amount, duration, color, consistency, temperature, note, timestamp, food_unit)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		babyID, syncGroupID, values.UserID, values.Type, values.SubType, values.Amount, values.Duration,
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

	sourceRecordID, err := insertRecord(ctx, tx, sourceBabyID, 0, values)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("insert source record: %w", err)
	}
	targets, err := a.syncTargetsForNewRecord(ctx, tx, sourceBabyID, values.Type)
	if err != nil {
		return 0, nil, nil, err
	}
	syncedRecordIDs := make([]int64, 0, len(targets))
	if len(targets) > 0 {
		if _, err := tx.ExecContext(ctx,
			"UPDATE records SET sync_group_id = ? WHERE id = ? AND baby_id = ?",
			sourceRecordID, sourceRecordID, sourceBabyID); err != nil {
			return 0, nil, nil, fmt.Errorf("link source record sync group: %w", err)
		}
	}
	for _, targetID := range targets {
		recordID, err := insertRecord(ctx, tx, targetID, sourceRecordID, values)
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

func (a *App) recordSyncGroupIDForMutation(
	ctx context.Context,
	tx *sql.Tx,
	recordID int64,
	babyID int64,
	recordType string,
	mutation recordSyncMutation,
) (int64, error) {
	var groupID int64
	if err := tx.QueryRowContext(ctx,
		"SELECT sync_group_id FROM records WHERE id = ? AND baby_id = ?",
		recordID, babyID).Scan(&groupID); err != nil {
		return 0, err
	}
	settings, err := a.readSyncSettings(ctx, tx)
	if err != nil {
		return 0, err
	}
	if !settings.Enabled || !containsString(settings.RecordTypes, recordType) {
		return 0, nil
	}
	switch mutation {
	case recordSyncEdit:
		if !settings.SyncEdits {
			return 0, nil
		}
	case recordSyncDelete:
		if !settings.SyncDeletes {
			return 0, nil
		}
	}
	return groupID, nil
}

func (a *App) updateRecordSynced(
	ctx context.Context,
	recordID int64,
	babyID int64,
	recordType string,
	values recordCreateValues,
) (int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin record update: %w", err)
	}
	defer tx.Rollback()

	groupID, err := a.recordSyncGroupIDForMutation(
		ctx, tx, recordID, babyID, recordType, recordSyncEdit,
	)
	if err != nil {
		return 0, fmt.Errorf("resolve record sync group for edit: %w", err)
	}
	query := `
		UPDATE records
		SET type = ?, sub_type = ?, amount = ?, duration = ?, color = ?, consistency = ?,
		    temperature = ?, note = ?, timestamp = ?, food_unit = ?
		WHERE id = ? AND baby_id = ?`
	args := []any{
		values.Type, values.SubType, values.Amount, values.Duration, values.Color,
		values.Consistency, values.Temperature, values.Note, values.Timestamp,
		values.FoodUnit, recordID, babyID,
	}
	if groupID > 0 {
		query = `
			UPDATE records
			SET type = ?, sub_type = ?, amount = ?, duration = ?, color = ?, consistency = ?,
			    temperature = ?, note = ?, timestamp = ?, food_unit = ?
			WHERE sync_group_id = ?`
		args = []any{
			values.Type, values.SubType, values.Amount, values.Duration, values.Color,
			values.Consistency, values.Temperature, values.Note, values.Timestamp,
			values.FoodUnit, groupID,
		}
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("update record: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("inspect updated record count: %w", err)
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit record update: %w", err)
	}
	return affected, nil
}

func (a *App) updateRecordFieldsSynced(
	ctx context.Context,
	recordID int64,
	babyID int64,
	recordType string,
	fields []string,
	args []any,
) (int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin record field update: %w", err)
	}
	defer tx.Rollback()

	groupID, err := a.recordSyncGroupIDForMutation(
		ctx, tx, recordID, babyID, recordType, recordSyncEdit,
	)
	if err != nil {
		return 0, fmt.Errorf("resolve record sync group for field edit: %w", err)
	}
	query := "UPDATE records SET " + strings.Join(fields, ", ") +
		" WHERE id = ? AND baby_id = ?"
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, recordID, babyID)
	if groupID > 0 {
		query = "UPDATE records SET " + strings.Join(fields, ", ") +
			" WHERE sync_group_id = ?"
		queryArgs = append([]any{}, args...)
		queryArgs = append(queryArgs, groupID)
	}
	result, err := tx.ExecContext(ctx, query, queryArgs...)
	if err != nil {
		return 0, fmt.Errorf("update record fields: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("inspect field update count: %w", err)
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit record field update: %w", err)
	}
	return affected, nil
}

func (a *App) deleteRecordSynced(
	ctx context.Context,
	recordID int64,
	babyID int64,
	recordType string,
) (int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin record delete: %w", err)
	}
	defer tx.Rollback()

	groupID, err := a.recordSyncGroupIDForMutation(
		ctx, tx, recordID, babyID, recordType, recordSyncDelete,
	)
	if err != nil {
		return 0, fmt.Errorf("resolve record sync group for delete: %w", err)
	}
	query := "DELETE FROM records WHERE id = ? AND baby_id = ?"
	args := []any{recordID, babyID}
	if groupID > 0 {
		query = "DELETE FROM records WHERE sync_group_id = ?"
		args = []any{groupID}
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("delete record: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("inspect deleted record count: %w", err)
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit record delete: %w", err)
	}
	return affected, nil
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
	var existingGroupID int64
	err := tx.QueryRowContext(ctx,
		`SELECT id, sync_group_id FROM vaccine_records
		 WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?`,
		sourceBabyID, vaccineName, doseIndex).Scan(&existingSourceID, &existingGroupID)
	if err == nil {
		groupID, groupErr := a.vaccineSyncGroupIDForMutation(
			ctx, tx, existingGroupID, recordSyncEdit,
		)
		if groupErr != nil {
			return 0, nil, nil, groupErr
		}
		query := `UPDATE vaccine_records SET vaccinated_date = ?, note = ?
			WHERE id = ? AND baby_id = ?`
		args := []any{vaccinatedDate, note, existingSourceID, sourceBabyID}
		if groupID > 0 {
			query = "UPDATE vaccine_records SET vaccinated_date = ?, note = ? WHERE sync_group_id = ?"
			args = []any{vaccinatedDate, note, groupID}
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return 0, nil, nil, fmt.Errorf("update source vaccine: %w", err)
		}
		if groupID == 0 {
			return existingSourceID, []int64{}, []int64{}, nil
		}
		targets, err := queryInt64s(ctx, tx,
			`SELECT baby_id FROM vaccine_records
			 WHERE sync_group_id = ? AND baby_id <> ? ORDER BY baby_id`,
			groupID, sourceBabyID)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("load updated vaccine targets: %w", err)
		}
		recordIDs, err := queryInt64s(ctx, tx,
			`SELECT id FROM vaccine_records
			 WHERE sync_group_id = ? AND baby_id <> ? ORDER BY baby_id`,
			groupID, sourceBabyID)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("load updated vaccine records: %w", err)
		}
		return existingSourceID, targets, recordIDs, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil, fmt.Errorf("query source vaccine: %w", err)
	}

	result, err := tx.ExecContext(ctx,
		`INSERT INTO vaccine_records
		 (baby_id, sync_group_id, vaccine_name, dose_index, vaccinated_date, note)
		 VALUES (?, 0, ?, ?, ?, ?)`,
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
			 (baby_id, sync_group_id, vaccine_name, dose_index, vaccinated_date, note)
			 VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT(baby_id, vaccine_name, dose_index) DO NOTHING`,
			targetID, sourceRecordID, vaccineName, doseIndex, vaccinatedDate, note)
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
	if len(targets) > 0 {
		if _, err := tx.ExecContext(ctx,
			"UPDATE vaccine_records SET sync_group_id = ? WHERE id = ? AND baby_id = ?",
			sourceRecordID, sourceRecordID, sourceBabyID); err != nil {
			return 0, nil, nil, fmt.Errorf("link source vaccine sync group: %w", err)
		}
	}
	return sourceRecordID, targets, syncedRecordIDs, nil
}

func (a *App) vaccineSyncGroupIDForMutation(
	ctx context.Context,
	tx *sql.Tx,
	groupID int64,
	mutation recordSyncMutation,
) (int64, error) {
	if groupID <= 0 {
		return 0, nil
	}
	settings, err := a.readSyncSettings(ctx, tx)
	if err != nil {
		return 0, err
	}
	if !settings.Enabled || !containsString(settings.RecordTypes, "vaccine") {
		return 0, nil
	}
	switch mutation {
	case recordSyncEdit:
		if !settings.SyncEdits {
			return 0, nil
		}
	case recordSyncDelete:
		if !settings.SyncDeletes {
			return 0, nil
		}
	}
	return groupID, nil
}

func queryInt64s(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]int64, 0)
	for rows.Next() {
		var value int64
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func (a *App) deleteVaccineRecordSynced(
	ctx context.Context,
	babyID int64,
	vaccineName string,
	doseIndex int64,
) (int64, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin vaccine delete: %w", err)
	}
	defer tx.Rollback()

	var recordID, groupID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id, sync_group_id FROM vaccine_records
		 WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?`,
		babyID, vaccineName, doseIndex).Scan(&recordID, &groupID); err != nil {
		return 0, err
	}
	groupID, err = a.vaccineSyncGroupIDForMutation(ctx, tx, groupID, recordSyncDelete)
	if err != nil {
		return 0, err
	}
	query := `DELETE FROM vaccine_records
		WHERE baby_id = ? AND vaccine_name = ? AND dose_index = ?`
	args := []any{babyID, vaccineName, doseIndex}
	if groupID > 0 {
		query = "DELETE FROM vaccine_records WHERE sync_group_id = ?"
		args = []any{groupID}
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("delete vaccine record: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("inspect deleted vaccine count: %w", err)
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit vaccine delete: %w", err)
	}
	return affected, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
