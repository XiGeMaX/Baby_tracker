package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestGrowthCalendarDatesFiltersByYearAndBaby(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)
	ctx := context.Background()

	if _, err := application.db.ExecContext(ctx,
		"UPDATE babies SET birth_date = '2024-01-01' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	secondBaby, err := application.db.ExecContext(ctx,
		"INSERT INTO babies (name, birth_date) VALUES ('二宝', '2025-01-01')")
	if err != nil {
		t.Fatal(err)
	}
	secondBabyID, err := secondBaby.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	records := []struct {
		babyID    int64
		timestamp string
	}{
		{1, "2023-12-31 23:59:59"},
		{1, "2024-02-29 08:00:00"},
		{1, "2024-02-29 20:00:00"},
		{1, "2024-12-31 23:59:59"},
		{1, "2025-01-01 00:00:00"},
		{secondBabyID, "2024-06-01 12:00:00"},
	}
	for _, record := range records {
		if _, err := application.db.ExecContext(ctx,
			`INSERT INTO records (baby_id, type, sub_type, amount, timestamp)
			 VALUES (?, 'feed', 'formula', 120, ?)`,
			record.babyID, record.timestamp); err != nil {
			t.Fatal(err)
		}
	}

	vaccines := []struct {
		babyID int64
		dose   int
		date   string
	}{
		{1, 1, "2023-12-31"},
		{1, 2, "2024-02-29"},
		{1, 3, "2025-01-01"},
		{secondBabyID, 1, "2024-03-01"},
	}
	for _, vaccine := range vaccines {
		if _, err := application.db.ExecContext(ctx,
			`INSERT INTO vaccine_records (baby_id, vaccine_name, dose_index, vaccinated_date)
			 VALUES (?, '历史疫苗', ?, ?)`,
			vaccine.babyID, vaccine.dose, vaccine.date); err != nil {
			t.Fatal(err)
		}
	}

	healthRecords := []struct {
		babyID int64
		label  string
		date   string
	}{
		{1, "1月龄", "2023-12-31"},
		{1, "3月龄", "2024-02-29"},
		{secondBabyID, "1月龄", "2024-06-01"},
	}
	for _, record := range healthRecords {
		if _, err := application.db.ExecContext(ctx,
			`INSERT INTO health_followup_records (baby_id, label, completed_date)
			 VALUES (?, ?, ?)`,
			record.babyID, record.label, record.date); err != nil {
			t.Fatal(err)
		}
	}

	countdowns := []struct {
		babyID int64
		date   string
	}{
		{1, "2023-12-31"},
		{1, "2024-02-29"},
		{1, "2025-01-01"},
		{secondBabyID, "2024-06-01"},
	}
	for _, countdown := range countdowns {
		if _, err := application.db.ExecContext(ctx,
			`INSERT INTO countdown_events (baby_id, title, target_date)
			 VALUES (?, '日历测试', ?)`,
			countdown.babyID, countdown.date); err != nil {
			t.Fatal(err)
		}
	}

	response := performRequest(application, httptest.NewRequest(
		http.MethodGet,
		"/api/growth-calendar/dates?year=2024&baby_id=1",
		nil,
	), cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("calendar status = %d, body = %s", response.Code, response.Body.String())
	}

	var payload growthCalendarDatesResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Year != 2024 {
		t.Fatalf("year = %d, want 2024", payload.Year)
	}
	if want := []string{"2024-02-29", "2024-12-31"}; !slices.Equal(payload.Records, want) {
		t.Fatalf("records = %v, want %v", payload.Records, want)
	}
	if want := []string{"2024-02-29"}; !slices.Equal(payload.Vaccines.Vaccinated, want) {
		t.Fatalf("vaccinated = %v, want %v", payload.Vaccines.Vaccinated, want)
	}
	if want := []string{"2024-02-29"}; !slices.Equal(payload.Health.Completed, want) {
		t.Fatalf("health completed = %v, want %v", payload.Health.Completed, want)
	}
	if len(payload.Countdowns) != 1 || payload.Countdowns[0].TargetDate != "2024-02-29" {
		t.Fatalf("countdowns = %+v, want only 2024-02-29", payload.Countdowns)
	}
	assertCalendarDatesHavePrefix(t, "vaccine overdue", payload.Vaccines.Overdue, "2024-")
	assertCalendarDatesHavePrefix(t, "vaccine upcoming", payload.Vaccines.Upcoming, "2024-")
	assertCalendarDatesHavePrefix(t, "health upcoming", payload.Health.Upcoming, "2024-")
	assertCalendarDatesHavePrefix(t, "health overdue", payload.Health.Overdue, "2024-")

	secondResponse := performRequest(application, httptest.NewRequest(
		http.MethodGet,
		"/api/growth-calendar/dates?year=2024&baby_id="+strconv.FormatInt(secondBabyID, 10),
		nil,
	), cookie)
	if secondResponse.Code != http.StatusOK {
		t.Fatalf("second baby calendar status = %d, body = %s",
			secondResponse.Code, secondResponse.Body.String())
	}
	var secondPayload growthCalendarDatesResponse
	if err := json.Unmarshal(secondResponse.Body.Bytes(), &secondPayload); err != nil {
		t.Fatal(err)
	}
	if want := []string{"2024-06-01"}; !slices.Equal(secondPayload.Records, want) {
		t.Fatalf("second baby records = %v, want %v", secondPayload.Records, want)
	}
	if want := []string{"2024-03-01"}; !slices.Equal(secondPayload.Vaccines.Vaccinated, want) {
		t.Fatalf("second baby vaccinated = %v, want %v", secondPayload.Vaccines.Vaccinated, want)
	}
	if want := []string{"2024-06-01"}; !slices.Equal(secondPayload.Health.Completed, want) {
		t.Fatalf("second baby health completed = %v, want %v", secondPayload.Health.Completed, want)
	}
	if len(secondPayload.Countdowns) != 1 ||
		secondPayload.Countdowns[0].TargetDate != "2024-06-01" {
		t.Fatalf("second baby countdowns = %+v, want only 2024-06-01", secondPayload.Countdowns)
	}
}

func TestGrowthCalendarDatesRequiresValidYear(t *testing.T) {
	application := newTestApp(t)
	cookie := loginAsAdmin(t, application)

	tests := []struct {
		name string
		path string
	}{
		{name: "missing year", path: "/api/growth-calendar/dates"},
		{name: "zero year", path: "/api/growth-calendar/dates?year=0"},
		{name: "too large", path: "/api/growth-calendar/dates?year=10000"},
		{name: "not an integer", path: "/api/growth-calendar/dates?year=2024.5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performRequest(application,
				httptest.NewRequest(http.MethodGet, test.path, nil), cookie)
			assertAPIError(t, response, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
		})
	}
}

func assertCalendarDatesHavePrefix(t *testing.T, label string, dates []string, prefix string) {
	t.Helper()
	for _, date := range dates {
		if !strings.HasPrefix(date, prefix) {
			t.Fatalf("%s contains date outside %s: %q", label, prefix, date)
		}
	}
}
