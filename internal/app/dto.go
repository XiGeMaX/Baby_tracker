package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

type Optional[T any] struct {
	Set   bool
	Value *T
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.Value = nil
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

type flexibleBool bool

func (b *flexibleBool) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	switch typed := value.(type) {
	case bool:
		*b = flexibleBool(typed)
	case float64:
		if typed != 0 && typed != 1 {
			return fmt.Errorf("invalid boolean value %v", typed)
		}
		*b = flexibleBool(typed == 1)
	case string:
		switch typed {
		case "1", "true", "yes", "on":
			*b = true
		case "0", "false", "no", "off", "":
			*b = false
		default:
			return fmt.Errorf("invalid boolean value %q", typed)
		}
	default:
		return errors.New("boolean value expected")
	}
	return nil
}

type userDTO struct {
	ID             int64  `json:"id"`
	Username       string `json:"username"`
	Nickname       string `json:"nickname"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	IsPrimaryAdmin bool   `json:"is_primary_admin"`
	ElderMode      bool   `json:"elder_mode"`
	ElderUIScale   int64  `json:"elder_ui_scale"`
	ElderTextScale int64  `json:"elder_text_scale"`
	CreatedAt      string `json:"created_at"`
}

type babyDTO struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Gender      string  `json:"gender"`
	BirthDate   string  `json:"birth_date"`
	Weight      float64 `json:"weight"`
	IsPremature bool    `json:"is_premature"`
	Color       string  `json:"color"`
	CreatedAt   string  `json:"created_at"`
}

type recordDTO struct {
	ID          int64    `json:"id"`
	BabyID      int64    `json:"baby_id"`
	UserID      *int64   `json:"user_id"`
	Type        string   `json:"type"`
	SubType     string   `json:"sub_type"`
	Amount      *float64 `json:"amount"`
	Duration    *int64   `json:"duration"`
	Color       string   `json:"color"`
	Consistency string   `json:"consistency"`
	Temperature *float64 `json:"temperature"`
	Note        string   `json:"note"`
	Timestamp   string   `json:"timestamp"`
	FoodUnit    string   `json:"food_unit"`
	CreatedAt   string   `json:"created_at"`
}

type quickButtonDTO struct {
	ID        int64   `json:"id"`
	Type      string  `json:"type"`
	SubType   string  `json:"sub_type"`
	Label     string  `json:"label"`
	Amount    float64 `json:"amount"`
	SortOrder int64   `json:"sort_order"`
	IsActive  bool    `json:"is_active"`
	FoodUnit  string  `json:"food_unit"`
	CreatedAt string  `json:"created_at"`
}

type growthLogDTO struct {
	ID           int64    `json:"id"`
	BabyID       int64    `json:"baby_id"`
	Weight       *float64 `json:"weight"`
	Height       *float64 `json:"height"`
	RecordedDate string   `json:"recorded_date"`
	Note         string   `json:"note"`
	CreatedAt    string   `json:"created_at"`
}

type auditLogDTO struct {
	ID         int64  `json:"id"`
	UserID     *int64 `json:"user_id"`
	Username   string `json:"username"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   *int64 `json:"target_id"`
	Detail     string `json:"detail"`
	CreatedAt  string `json:"created_at"`
}

type countdownDTO struct {
	ID         int64  `json:"id"`
	BabyID     int64  `json:"baby_id"`
	Title      string `json:"title"`
	TargetDate string `json:"target_date"`
	Note       string `json:"note"`
	CreatedAt  string `json:"created_at"`
	DaysLeft   *int64 `json:"days_left"`
}

type vaccineRecordDTO struct {
	ID             int64  `json:"id"`
	BabyID         int64  `json:"baby_id"`
	VaccineName    string `json:"vaccine_name"`
	DoseIndex      int64  `json:"dose_index"`
	VaccinatedDate string `json:"vaccinated_date"`
	Note           string `json:"note"`
	CreatedAt      string `json:"created_at"`
}

type healthFollowupRecordDTO struct {
	ID            int64  `json:"id"`
	BabyID        int64  `json:"baby_id"`
	Label         string `json:"label"`
	CompletedDate string `json:"completed_date"`
	Note          string `json:"note"`
	CreatedAt     string `json:"created_at"`
}

const babySelectColumns = `
	id, name, gender, birth_date, weight, is_premature, color, created_at`

const recordSelectColumns = `
	id, baby_id, user_id, type, sub_type, amount, duration,
	COALESCE(color, ''), COALESCE(consistency, ''), temperature,
	COALESCE(note, ''), timestamp, COALESCE(food_unit, ''), created_at`

const quickButtonSelectColumns = `
	id, type, sub_type, label, COALESCE(amount, 0), sort_order, is_active,
	COALESCE(food_unit, ''), created_at`

const growthLogSelectColumns = `
	id, baby_id, weight, height, recorded_date, COALESCE(note, ''), created_at`

const vaccineRecordSelectColumns = `
	id, baby_id, vaccine_name, dose_index, vaccinated_date, COALESCE(note, ''), created_at`

const healthFollowupRecordSelectColumns = `
	id, baby_id, label, completed_date, COALESCE(note, ''), created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBaby(scanner rowScanner) (babyDTO, error) {
	var value babyDTO
	var isPremature int64
	err := scanner.Scan(
		&value.ID, &value.Name, &value.Gender, &value.BirthDate, &value.Weight,
		&isPremature, &value.Color, &value.CreatedAt,
	)
	value.IsPremature = isPremature != 0
	return value, err
}

func scanRecord(scanner rowScanner) (recordDTO, error) {
	var value recordDTO
	var userID, duration sql.NullInt64
	var amount, temperature sql.NullFloat64
	err := scanner.Scan(
		&value.ID, &value.BabyID, &userID, &value.Type, &value.SubType, &amount,
		&duration, &value.Color, &value.Consistency, &temperature, &value.Note,
		&value.Timestamp, &value.FoodUnit, &value.CreatedAt,
	)
	if userID.Valid {
		value.UserID = &userID.Int64
	}
	if amount.Valid {
		value.Amount = &amount.Float64
	}
	if duration.Valid {
		value.Duration = &duration.Int64
	}
	if temperature.Valid {
		value.Temperature = &temperature.Float64
	}
	return value, err
}

func scanQuickButton(scanner rowScanner) (quickButtonDTO, error) {
	var value quickButtonDTO
	var isActive int64
	err := scanner.Scan(
		&value.ID, &value.Type, &value.SubType, &value.Label, &value.Amount,
		&value.SortOrder, &isActive, &value.FoodUnit, &value.CreatedAt,
	)
	value.IsActive = isActive != 0
	return value, err
}

func scanGrowthLog(scanner rowScanner) (growthLogDTO, error) {
	var value growthLogDTO
	var weight, height sql.NullFloat64
	err := scanner.Scan(
		&value.ID, &value.BabyID, &weight, &height, &value.RecordedDate,
		&value.Note, &value.CreatedAt,
	)
	if weight.Valid {
		value.Weight = &weight.Float64
	}
	if height.Valid {
		value.Height = &height.Float64
	}
	return value, err
}

func scanAuditLog(scanner rowScanner) (auditLogDTO, error) {
	var value auditLogDTO
	var userID, targetID sql.NullInt64
	err := scanner.Scan(
		&value.ID, &userID, &value.Username, &value.Action, &value.TargetType,
		&targetID, &value.Detail, &value.CreatedAt,
	)
	if userID.Valid {
		value.UserID = &userID.Int64
	}
	if targetID.Valid {
		value.TargetID = &targetID.Int64
	}
	return value, err
}

func scanCountdown(scanner rowScanner) (countdownDTO, error) {
	var value countdownDTO
	err := scanner.Scan(
		&value.ID, &value.BabyID, &value.Title, &value.TargetDate,
		&value.Note, &value.CreatedAt,
	)
	return value, err
}

func scanVaccineRecord(scanner rowScanner) (vaccineRecordDTO, error) {
	var value vaccineRecordDTO
	err := scanner.Scan(
		&value.ID, &value.BabyID, &value.VaccineName, &value.DoseIndex,
		&value.VaccinatedDate, &value.Note, &value.CreatedAt,
	)
	return value, err
}

func scanHealthFollowupRecord(scanner rowScanner) (healthFollowupRecordDTO, error) {
	var value healthFollowupRecordDTO
	err := scanner.Scan(
		&value.ID, &value.BabyID, &value.Label, &value.CompletedDate,
		&value.Note, &value.CreatedAt,
	)
	return value, err
}

func (a *App) countRows(ctx context.Context, query string, args ...any) (int, error) {
	var total int
	if err := a.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (a *App) queryRecordDTOs(ctx context.Context, query string, args ...any) ([]recordDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]recordDTO, 0)
	for rows.Next() {
		value, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryQuickButtonDTOs(ctx context.Context, query string, args ...any) ([]quickButtonDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]quickButtonDTO, 0)
	for rows.Next() {
		value, err := scanQuickButton(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryGrowthLogDTOs(ctx context.Context, query string, args ...any) ([]growthLogDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]growthLogDTO, 0)
	for rows.Next() {
		value, err := scanGrowthLog(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryBabyDTOs(ctx context.Context, query string, args ...any) ([]babyDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]babyDTO, 0)
	for rows.Next() {
		value, err := scanBaby(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryCountdownDTOs(ctx context.Context, query string, args ...any) ([]countdownDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]countdownDTO, 0)
	for rows.Next() {
		value, err := scanCountdown(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryVaccineRecordDTOs(ctx context.Context, query string, args ...any) ([]vaccineRecordDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]vaccineRecordDTO, 0)
	for rows.Next() {
		value, err := scanVaccineRecord(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) queryHealthFollowupRecordDTOs(ctx context.Context, query string, args ...any) ([]healthFollowupRecordDTO, error) {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]healthFollowupRecordDTO, 0)
	for rows.Next() {
		value, err := scanHealthFollowupRecord(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (a *App) babyDTOByID(ctx context.Context, id int64) (babyDTO, error) {
	return scanBaby(a.db.QueryRowContext(ctx,
		"SELECT "+babySelectColumns+" FROM babies WHERE id = ?", id))
}

func (a *App) recordDTOByID(ctx context.Context, id, babyID int64) (recordDTO, error) {
	return scanRecord(a.db.QueryRowContext(ctx,
		"SELECT "+recordSelectColumns+" FROM records WHERE id = ? AND baby_id = ?", id, babyID))
}

func (a *App) quickButtonDTOByID(ctx context.Context, id int64, activeOnly bool) (quickButtonDTO, error) {
	query := "SELECT " + quickButtonSelectColumns + " FROM quick_buttons WHERE id = ?"
	if activeOnly {
		query += " AND is_active = 1"
	}
	return scanQuickButton(a.db.QueryRowContext(ctx, query, id))
}

func (a *App) growthLogDTOByID(ctx context.Context, id, babyID int64) (growthLogDTO, error) {
	return scanGrowthLog(a.db.QueryRowContext(ctx,
		"SELECT "+growthLogSelectColumns+" FROM weight_logs WHERE id = ? AND baby_id = ?",
		id, babyID))
}

func apiUserDTOFromMap(user map[string]any) userDTO {
	if user == nil {
		return userDTO{}
	}
	return userDTO{
		ID:             userID(user),
		Username:       stringValue(user["username"]),
		Nickname:       stringValue(user["nickname"]),
		Role:           stringValue(user["role"]),
		Status:         stringValue(user["status"]),
		IsPrimaryAdmin: intValue(user["is_primary_admin"]) == 1,
		ElderMode:      intValue(user["elder_mode"]) == 1,
		ElderUIScale:   elderUIScaleFromMap(user),
		ElderTextScale: elderTextScaleFromMap(user),
		CreatedAt:      stringValue(user["created_at"]),
	}
}

func (a *App) userDTOByID(ctx context.Context, id int64) (userDTO, error) {
	var value userDTO
	var isPrimaryAdmin, elderMode int64
	err := a.db.QueryRowContext(ctx, `
		SELECT id, username, nickname, role, status, is_primary_admin, elder_mode,
		       elder_ui_scale, elder_text_scale, created_at
		FROM users WHERE id = ?`, id).Scan(
		&value.ID, &value.Username, &value.Nickname, &value.Role, &value.Status,
		&isPrimaryAdmin, &elderMode, &value.ElderUIScale, &value.ElderTextScale,
		&value.CreatedAt,
	)
	value.IsPrimaryAdmin = isPrimaryAdmin == 1
	value.ElderMode = elderMode == 1
	return value, err
}

func (a *App) userByUsername(ctx context.Context, username string) (map[string]any, error) {
	return a.queryOne(ctx,
		`SELECT id, username, password_hash, nickname, role, status, session_version,
		        is_primary_admin, elder_mode, elder_ui_scale, elder_text_scale, created_at
		 FROM users WHERE username = ?`, username)
}

func elderUIScaleFromMap(user map[string]any) int64 {
	scale := intValue(user["elder_ui_scale"])
	if scale < elderUIMinScale || scale > elderUIMaxScale {
		return 100
	}
	return scale
}

func elderTextScaleFromMap(user map[string]any) int64 {
	scale := intValue(user["elder_text_scale"])
	if scale < elderTextMinScale || scale > elderTextMaxScale {
		return 100
	}
	return scale
}
