package app

import (
	"fmt"
	"strings"
)

const (
	minRecordAmount      = 0
	maxRecordAmount      = 100000
	minRecordDuration    = 0
	maxRecordDuration    = 1440
	minRecordTemperature = 30
	maxRecordTemperature = 45
	minBabyWeight        = 0.5
	maxBabyWeight        = 10
)

var knownRecordSubTypes = map[string]string{
	"breast_left":  "feed",
	"breast_right": "feed",
	"formula":      "feed",
	"water":        "feed",
	"pumped":       "feed",
	"solid_food":   "feed",
	"urine":        "excrete",
	"stool":        "excrete",
	"both":         "excrete",
	"vomit":        "symptom",
	"fever":        "symptom",
	"jaundice":     "symptom",
	"rash":         "symptom",
	"vitamin_d":    "supplement",
	"vitamin_ad":   "supplement",
	"iron":         "supplement",
	"calcium":      "supplement",
	"dha":          "supplement",
	"probiotics":   "supplement",
}

type recordCreateInput struct {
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
	ResponseDay string   `json:"_date"`
}

type recordPatchInput struct {
	Type        Optional[string]  `json:"type"`
	SubType     Optional[string]  `json:"sub_type"`
	Amount      Optional[float64] `json:"amount"`
	Duration    Optional[int64]   `json:"duration"`
	Color       Optional[string]  `json:"color"`
	Consistency Optional[string]  `json:"consistency"`
	Temperature Optional[float64] `json:"temperature"`
	Note        Optional[string]  `json:"note"`
	Timestamp   Optional[string]  `json:"timestamp"`
	FoodUnit    Optional[string]  `json:"food_unit"`
	ResponseDay Optional[string]  `json:"_date"`
}

type quickRecordInput struct {
	Timestamp string `json:"timestamp"`
	Date      string `json:"date"`
}

type quickButtonCreateInput struct {
	Type      string        `json:"type"`
	SubType   string        `json:"sub_type"`
	Label     string        `json:"label"`
	Amount    *float64      `json:"amount"`
	SortOrder *int64        `json:"sort_order"`
	IsActive  *flexibleBool `json:"is_active"`
	FoodUnit  string        `json:"food_unit"`
}

type quickButtonPatchInput struct {
	Type      Optional[string]       `json:"type"`
	SubType   Optional[string]       `json:"sub_type"`
	Label     Optional[string]       `json:"label"`
	Amount    Optional[float64]      `json:"amount"`
	SortOrder Optional[int64]        `json:"sort_order"`
	IsActive  Optional[flexibleBool] `json:"is_active"`
	FoodUnit  Optional[string]       `json:"food_unit"`
}

type countdownCreateInput struct {
	Title      string `json:"title"`
	TargetDate string `json:"target_date"`
	Note       string `json:"note"`
}

type countdownPatchInput struct {
	Title      Optional[string] `json:"title"`
	TargetDate Optional[string] `json:"target_date"`
	Note       Optional[string] `json:"note"`
}

type countdownValues struct {
	Title      string
	TargetDate string
	Note       string
}

type growthCreateInput struct {
	Weight       *float64 `json:"weight"`
	Height       *float64 `json:"height"`
	RecordedDate string   `json:"recorded_date"`
	Note         string   `json:"note"`
}

type growthPatchInput struct {
	Weight       Optional[float64] `json:"weight"`
	Height       Optional[float64] `json:"height"`
	RecordedDate Optional[string]  `json:"recorded_date"`
	Note         Optional[string]  `json:"note"`
}

type growthValues struct {
	Weight       *float64
	Height       *float64
	RecordedDate string
	Note         string
}

type vaccineRecordInput struct {
	VaccineName    string `json:"vaccine_name"`
	DoseIndex      int64  `json:"dose_index"`
	VaccinatedDate string `json:"vaccinated_date"`
	Note           string `json:"note"`
}

type vaccinePlanInput struct {
	VaccineName   string `json:"vaccine_name"`
	DoseIndex     int64  `json:"dose_index"`
	CustomDueDate string `json:"custom_due_date"`
}

type vaccineCustomDoseInput struct {
	DoseIndex int64  `json:"dose_index"`
	DueDate   string `json:"due_date"`
	Note      string `json:"note"`
}

type vaccineCustomPlanInput struct {
	VaccineName string                   `json:"vaccine_name"`
	Doses       []vaccineCustomDoseInput `json:"doses"`
}

type healthRecordInput struct {
	Label         string `json:"label"`
	CompletedDate string `json:"completed_date"`
	Note          string `json:"note"`
}

type healthPlanInput struct {
	Label         string `json:"label"`
	CustomDueDate string `json:"custom_due_date"`
}

type babyInput struct {
	Name        string        `json:"name"`
	Gender      string        `json:"gender"`
	BirthDate   string        `json:"birth_date"`
	Weight      *float64      `json:"weight"`
	IsPremature *flexibleBool `json:"is_premature"`
	Color       string        `json:"color"`
}

type babyPatchInput struct {
	Name        Optional[string]       `json:"name"`
	Gender      Optional[string]       `json:"gender"`
	BirthDate   Optional[string]       `json:"birth_date"`
	Weight      Optional[float64]      `json:"weight"`
	IsPremature Optional[flexibleBool] `json:"is_premature"`
	Color       Optional[string]       `json:"color"`
}

type syncSettingsPatchInput struct {
	Enabled       Optional[bool]     `json:"enabled"`
	SyncEdits     Optional[bool]     `json:"sync_edits"`
	SyncDeletes   Optional[bool]     `json:"sync_deletes"`
	RecordTypes   Optional[[]string] `json:"record_types"`
	TargetBabyIDs Optional[[]int64]  `json:"target_baby_ids"`
}

type authPreferencesInput struct {
	ActiveBabyID int64 `json:"active_baby_id"`
}

type userPatchInput struct {
	Status         Optional[string]       `json:"status"`
	Username       Optional[string]       `json:"username"`
	Password       Optional[string]       `json:"password"`
	Role           Optional[string]       `json:"role"`
	ElderMode      Optional[flexibleBool] `json:"elder_mode"`
	ElderUIScale   Optional[int64]        `json:"elder_ui_scale"`
	ElderTextScale Optional[int64]        `json:"elder_text_scale"`
}

func validateRecordState(typ, subType string, amount *float64, duration *int64, temperature *float64) error {
	typ = strings.TrimSpace(typ)
	subType = strings.TrimSpace(subType)
	if !validRecordType(typ) {
		return errorsNewRecord("无效的记录类型")
	}
	if subType == "" {
		return errorsNewRecord("缺少 sub_type")
	}
	if expectedType := knownRecordSubTypes[subType]; expectedType != "" && expectedType != typ {
		return errorsNewRecord(fmt.Sprintf("sub_type %s 不属于记录类型 %s", subType, typ))
	}
	if err := validateOptionalFinite(amount, "amount", minRecordAmount, maxRecordAmount); err != nil {
		return errorsNewRecord(err.Error())
	}
	if duration != nil {
		if *duration < minRecordDuration || *duration > maxRecordDuration {
			return errorsNewRecord(fmt.Sprintf("duration 需在 %d-%d 之间", minRecordDuration, maxRecordDuration))
		}
	}
	if err := validateOptionalFinite(temperature, "temperature", minRecordTemperature, maxRecordTemperature); err != nil {
		return errorsNewRecord(err.Error())
	}
	return nil
}

func normalizeRecordCreateInput(input recordCreateInput, userID int64) (recordCreateValues, error) {
	input.Type = strings.TrimSpace(input.Type)
	input.SubType = strings.TrimSpace(input.SubType)
	input.Timestamp = strings.TrimSpace(input.Timestamp)
	if input.Timestamp == "" {
		input.Timestamp = nowTimestamp()
	}
	timestamp, err := parseTimestamp(input.Timestamp)
	if err != nil {
		return recordCreateValues{}, errorsNewRecord("timestamp 格式无效，需 YYYY-MM-DD HH:MM:SS")
	}
	if err := validateRecordState(input.Type, input.SubType, input.Amount, input.Duration, input.Temperature); err != nil {
		return recordCreateValues{}, err
	}
	if input.ResponseDay != "" {
		if _, err := parseDate(input.ResponseDay); err != nil {
			return recordCreateValues{}, errorsNewRecord("_date 格式无效，需 YYYY-MM-DD")
		}
	}
	return recordCreateValues{
		UserID:      userID,
		Type:        input.Type,
		SubType:     input.SubType,
		Amount:      optionalFloatValue(input.Amount),
		Duration:    optionalIntValue(input.Duration),
		Color:       strings.TrimSpace(input.Color),
		Consistency: strings.TrimSpace(input.Consistency),
		Temperature: optionalFloatValue(input.Temperature),
		Note:        strings.TrimSpace(input.Note),
		Timestamp:   timestamp,
		FoodUnit:    strings.TrimSpace(input.FoodUnit),
	}, nil
}

func recordCreateValuesFromDTO(record recordDTO) recordCreateValues {
	return recordCreateValues{
		UserID:      record.UserID,
		Type:        record.Type,
		SubType:     record.SubType,
		Amount:      optionalFloatValue(record.Amount),
		Duration:    optionalIntValue(record.Duration),
		Color:       record.Color,
		Consistency: record.Consistency,
		Temperature: optionalFloatValue(record.Temperature),
		Note:        record.Note,
		Timestamp:   record.Timestamp,
		FoodUnit:    record.FoodUnit,
	}
}

func applyRecordPatch(values recordCreateValues, input recordPatchInput) (recordCreateValues, error) {
	if input.Type.Set {
		if input.Type.Value == nil {
			return values, errorsNewRecord("type 不能为 null")
		}
		values.Type = strings.TrimSpace(*input.Type.Value)
	}
	if input.SubType.Set {
		if input.SubType.Value == nil {
			return values, errorsNewRecord("sub_type 不能为 null")
		}
		values.SubType = strings.TrimSpace(*input.SubType.Value)
	}
	if input.Amount.Set {
		values.Amount = optionalFloatValue(input.Amount.Value)
	}
	if input.Duration.Set {
		values.Duration = optionalIntValue(input.Duration.Value)
	}
	if input.Color.Set {
		values.Color = optionalStringValue(input.Color.Value)
	}
	if input.Consistency.Set {
		values.Consistency = optionalStringValue(input.Consistency.Value)
	}
	if input.Temperature.Set {
		values.Temperature = optionalFloatValue(input.Temperature.Value)
	}
	if input.Note.Set {
		values.Note = optionalStringValue(input.Note.Value)
	}
	if input.FoodUnit.Set {
		values.FoodUnit = optionalStringValue(input.FoodUnit.Value)
	}
	if input.Timestamp.Set {
		if input.Timestamp.Value == nil || strings.TrimSpace(*input.Timestamp.Value) == "" {
			return values, errorsNewRecord("timestamp 不能为空")
		}
		timestamp, err := parseTimestamp(*input.Timestamp.Value)
		if err != nil {
			return values, errorsNewRecord("timestamp 格式无效，需 YYYY-MM-DD HH:MM:SS")
		}
		values.Timestamp = timestamp
	}
	if input.ResponseDay.Set && input.ResponseDay.Value != nil && *input.ResponseDay.Value != "" {
		if _, err := parseDate(*input.ResponseDay.Value); err != nil {
			return values, errorsNewRecord("_date 格式无效，需 YYYY-MM-DD")
		}
	}
	if err := validateRecordState(
		values.Type, values.SubType,
		asFloatPointer(values.Amount), asIntPointer(values.Duration), asFloatPointer(values.Temperature),
	); err != nil {
		return values, err
	}
	return values, nil
}

func validateQuickButtonState(typ, subType, label string, amount *float64, sortOrder *int64) error {
	if err := validateRecordState(typ, subType, amount, nil, nil); err != nil {
		return err
	}
	if strings.TrimSpace(label) == "" {
		return errorsNewRecord("缺少 label")
	}
	if sortOrder != nil {
		if *sortOrder < 0 || *sortOrder > 100000 {
			return errorsNewRecord("sort_order 需在 0-100000 之间")
		}
	}
	return nil
}

func normalizeGrowthInput(input growthCreateInput) (growthValues, error) {
	values := growthValues{
		Weight:       input.Weight,
		Height:       input.Height,
		RecordedDate: strings.TrimSpace(input.RecordedDate),
		Note:         strings.TrimSpace(input.Note),
	}
	if err := validateGrowthState(values); err != nil {
		return growthValues{}, err
	}
	return values, nil
}

func normalizeCountdownInput(input countdownCreateInput) (countdownValues, error) {
	values := countdownValues{
		Title:      strings.TrimSpace(input.Title),
		TargetDate: strings.TrimSpace(input.TargetDate),
		Note:       strings.TrimSpace(input.Note),
	}
	if err := validateCountdownValues(values); err != nil {
		return countdownValues{}, err
	}
	return values, nil
}

func applyCountdownPatch(existing countdownDTO, input countdownPatchInput) (countdownValues, error) {
	values := countdownValues{
		Title:      existing.Title,
		TargetDate: existing.TargetDate,
		Note:       existing.Note,
	}
	if input.Title.Set {
		if input.Title.Value == nil {
			return countdownValues{}, errorsNewRecord("title 不能为 null")
		}
		values.Title = strings.TrimSpace(*input.Title.Value)
	}
	if input.TargetDate.Set {
		if input.TargetDate.Value == nil {
			return countdownValues{}, errorsNewRecord("target_date 不能为 null")
		}
		values.TargetDate = strings.TrimSpace(*input.TargetDate.Value)
	}
	if input.Note.Set {
		values.Note = optionalStringValue(input.Note.Value)
	}
	if err := validateCountdownValues(values); err != nil {
		return countdownValues{}, err
	}
	return values, nil
}

func validateCountdownValues(values countdownValues) error {
	if values.Title == "" || values.TargetDate == "" {
		return errorsNewRecord("标题和日期不能为空")
	}
	if len([]rune(values.Title)) > 200 {
		return errorsNewRecord("标题长度不能超过 200 个字符")
	}
	if _, err := parseDate(values.TargetDate); err != nil {
		return errorsNewRecord("日期格式无效")
	}
	return nil
}

func applyGrowthPatch(existing growthLogDTO, input growthPatchInput) (growthValues, error) {
	values := growthValues{
		Weight:       existing.Weight,
		Height:       existing.Height,
		RecordedDate: existing.RecordedDate,
		Note:         existing.Note,
	}
	if input.Weight.Set {
		values.Weight = input.Weight.Value
	}
	if input.Height.Set {
		values.Height = input.Height.Value
	}
	if input.RecordedDate.Set {
		if input.RecordedDate.Value == nil {
			return growthValues{}, errorsNewRecord("recorded_date 不能为 null")
		}
		values.RecordedDate = strings.TrimSpace(*input.RecordedDate.Value)
	}
	if input.Note.Set {
		values.Note = optionalStringValue(input.Note.Value)
	}
	if err := validateGrowthState(values); err != nil {
		return growthValues{}, err
	}
	return values, nil
}

func validateGrowthState(values growthValues) error {
	if values.Weight == nil && values.Height == nil {
		return errorsNewRecord("请至少填写体重或身高")
	}
	if err := validateOptionalFinite(values.Weight, "体重", minGrowthWeight, maxGrowthWeight); err != nil {
		return errorsNewRecord(err.Error())
	}
	if err := validateOptionalFinite(values.Height, "身高", minGrowthHeight, maxGrowthHeight); err != nil {
		return errorsNewRecord(err.Error())
	}
	if values.RecordedDate == "" {
		return errorsNewRecord("请选择日期")
	}
	if _, err := parseDate(values.RecordedDate); err != nil {
		return errorsNewRecord("日期格式无效")
	}
	return nil
}

func normalizeVaccineRecordInput(input vaccineRecordInput) (vaccineRecordInput, error) {
	input.VaccineName = strings.TrimSpace(input.VaccineName)
	input.VaccinatedDate = strings.TrimSpace(input.VaccinatedDate)
	input.Note = strings.TrimSpace(input.Note)
	if input.VaccineName == "" || input.DoseIndex <= 0 || input.DoseIndex > 100 {
		return vaccineRecordInput{}, errorsNewRecord("vaccine_name 和 dose_index 无效")
	}
	if _, err := parseDate(input.VaccinatedDate); err != nil {
		return vaccineRecordInput{}, errorsNewRecord("接种日期格式无效")
	}
	return input, nil
}

func normalizeVaccinePlanInput(input vaccinePlanInput) (vaccinePlanInput, error) {
	input.VaccineName = strings.TrimSpace(input.VaccineName)
	input.CustomDueDate = strings.TrimSpace(input.CustomDueDate)
	if input.VaccineName == "" || input.DoseIndex <= 0 || input.DoseIndex > 100 {
		return vaccinePlanInput{}, errorsNewRecord("vaccine_name 和 dose_index 无效")
	}
	if _, err := parseDate(input.CustomDueDate); err != nil {
		return vaccinePlanInput{}, errorsNewRecord("计划日期格式无效")
	}
	return input, nil
}

func normalizeVaccineCustomPlanInput(input vaccineCustomPlanInput) (vaccineCustomPlanInput, error) {
	input.VaccineName = strings.TrimSpace(input.VaccineName)
	if input.VaccineName == "" {
		return vaccineCustomPlanInput{}, errorsNewRecord("请输入疫苗名称")
	}
	if len(input.Doses) == 0 {
		return vaccineCustomPlanInput{}, errorsNewRecord("请至少添加一剂")
	}
	seen := make(map[int64]bool, len(input.Doses))
	for index := range input.Doses {
		dose := &input.Doses[index]
		dose.DueDate = strings.TrimSpace(dose.DueDate)
		dose.Note = strings.TrimSpace(dose.Note)
		if dose.DoseIndex <= 0 || dose.DoseIndex > 100 || seen[dose.DoseIndex] {
			return vaccineCustomPlanInput{}, errorsNewRecord("dose_index 必须是 1-100 之间且不重复")
		}
		if _, err := parseDate(dose.DueDate); err != nil {
			return vaccineCustomPlanInput{}, errorsNewRecord("计划日期格式无效")
		}
		seen[dose.DoseIndex] = true
	}
	return input, nil
}

func normalizeHealthRecordInput(input healthRecordInput) (healthRecordInput, error) {
	input.Label = strings.TrimSpace(input.Label)
	input.CompletedDate = strings.TrimSpace(input.CompletedDate)
	input.Note = strings.TrimSpace(input.Note)
	if input.Label == "" {
		return healthRecordInput{}, errorsNewRecord("缺少随访名称")
	}
	if input.CompletedDate == "" {
		input.CompletedDate = today().Format("2006-01-02")
	}
	if _, err := parseDate(input.CompletedDate); err != nil {
		return healthRecordInput{}, errorsNewRecord("随访日期格式无效")
	}
	return input, nil
}

func normalizeHealthPlanInput(input healthPlanInput) (healthPlanInput, error) {
	input.Label = strings.TrimSpace(input.Label)
	input.CustomDueDate = strings.TrimSpace(input.CustomDueDate)
	if input.Label == "" {
		return healthPlanInput{}, errorsNewRecord("缺少随访名称")
	}
	if _, err := parseDate(input.CustomDueDate); err != nil {
		return healthPlanInput{}, errorsNewRecord("计划日期格式无效")
	}
	return input, nil
}

type recordValidationError string

func (e recordValidationError) Error() string {
	return string(e)
}

func errorsNewRecord(message string) error {
	return recordValidationError(message)
}

func optionalFloatValue(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func optionalIntValue(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func optionalStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func asFloatPointer(value any) *float64 {
	switch typed := value.(type) {
	case int:
		converted := float64(typed)
		return &converted
	case int64:
		converted := float64(typed)
		return &converted
	case float32:
		converted := float64(typed)
		return &converted
	case float64:
		return &typed
	case *int:
		if typed == nil {
			return nil
		}
		converted := float64(*typed)
		return &converted
	case *int64:
		if typed == nil {
			return nil
		}
		converted := float64(*typed)
		return &converted
	case *float32:
		if typed == nil {
			return nil
		}
		converted := float64(*typed)
		return &converted
	case *float64:
		return typed
	default:
		return nil
	}
}

func asIntPointer(value any) *int64 {
	switch typed := value.(type) {
	case int:
		converted := int64(typed)
		return &converted
	case int64:
		return &typed
	case *int:
		if typed == nil {
			return nil
		}
		converted := int64(*typed)
		return &converted
	case *int64:
		return typed
	default:
		return nil
	}
}
