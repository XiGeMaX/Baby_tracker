package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

type growthCalendarDatesResponse struct {
	Year       int                  `json:"year"`
	Records    []string             `json:"records"`
	Vaccines   calendarVaccineDates `json:"vaccines"`
	Health     calendarHealthDates  `json:"health"`
	Countdowns []countdownDTO       `json:"countdowns"`
}

type calendarVaccineDates struct {
	Vaccinated []string `json:"vaccinated"`
	Overdue    []string `json:"overdue"`
	Upcoming   []string `json:"upcoming"`
}

type calendarHealthDates struct {
	Completed []string `json:"completed"`
	Upcoming  []string `json:"upcoming"`
	Overdue   []string `json:"overdue"`
}

func (a *App) getGrowthCalendarDates(w http.ResponseWriter, r *http.Request) {
	year, err := requiredCalendarYear(r)
	if err != nil {
		writeValidationError(w, err.Error(), nil)
		return
	}
	babyID, err := a.requestScopedBabyID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	payload, err := a.growthCalendarDates(withBabyID(r.Context(), babyID), babyID, year)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载日历日期失败")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) growthCalendarDates(
	ctx context.Context,
	babyID int64,
	year int,
) (growthCalendarDatesResponse, error) {
	response := growthCalendarDatesResponse{
		Year:    year,
		Records: []string{},
		Vaccines: calendarVaccineDates{
			Vaccinated: []string{},
			Overdue:    []string{},
			Upcoming:   []string{},
		},
		Health: calendarHealthDates{
			Completed: []string{},
			Upcoming:  []string{},
			Overdue:   []string{},
		},
		Countdowns: []countdownDTO{},
	}

	startDate, endDate := calendarYearBounds(year)
	startTimestamp := startDate + " 00:00:00"
	endTimestamp := endDate + " 23:59:59"
	prefix := fmt.Sprintf("%04d-", year)

	recordRows, err := a.queryMaps(ctx, `
		SELECT DISTINCT substr(timestamp, 1, 10) AS d
		FROM records
		WHERE baby_id = ? AND timestamp >= ? AND timestamp <= ?
		ORDER BY d`, babyID, startTimestamp, endTimestamp)
	if err != nil {
		return response, err
	}
	for _, row := range recordRows {
		if date := stringValue(row["d"]); date != "" {
			response.Records = append(response.Records, date)
		}
	}

	vaccinatedRows, err := a.queryMaps(ctx, `
		SELECT vaccinated_date
		FROM vaccine_records
		WHERE baby_id = ? AND vaccinated_date >= ? AND vaccinated_date <= ?
		ORDER BY vaccinated_date, id`, babyID, startDate, endDate)
	if err != nil {
		return response, err
	}
	for _, row := range vaccinatedRows {
		if date := stringValue(row["vaccinated_date"]); date != "" {
			response.Vaccines.Vaccinated = append(response.Vaccines.Vaccinated, date)
		}
	}
	vaccineSchedule, _, message, err := a.vaccineScheduleData(ctx)
	if err != nil {
		return response, err
	}
	if message == "" {
		for _, item := range vaccineSchedule {
			date := stringValue(item["due_date"])
			if !strings.HasPrefix(date, prefix) {
				continue
			}
			switch stringValue(item["status"]) {
			case "overdue":
				response.Vaccines.Overdue = append(response.Vaccines.Overdue, date)
			case "upcoming":
				response.Vaccines.Upcoming = append(response.Vaccines.Upcoming, date)
			}
		}
	}

	healthSchedule, _, message, err := a.healthScheduleData(ctx)
	if err != nil {
		return response, err
	}
	if message == "" {
		for _, item := range healthSchedule {
			switch stringValue(item["status"]) {
			case "done":
				if date := stringValue(item["completed_date"]); strings.HasPrefix(date, prefix) {
					response.Health.Completed = append(response.Health.Completed, date)
				}
			case "upcoming":
				if date := stringValue(item["due_date"]); strings.HasPrefix(date, prefix) {
					response.Health.Upcoming = append(response.Health.Upcoming, date)
				}
			case "overdue":
				if date := stringValue(item["due_date"]); strings.HasPrefix(date, prefix) {
					response.Health.Overdue = append(response.Health.Overdue, date)
				}
			}
		}
	}

	countdowns, err := a.queryCountdownDTOs(ctx, `
		SELECT id, baby_id, title, target_date, COALESCE(note, ''), created_at
		FROM countdown_events
		WHERE baby_id = ? AND target_date >= ? AND target_date <= ?
		ORDER BY target_date, id`, babyID, startDate, endDate)
	if err != nil {
		return response, err
	}
	setCountdownDaysLeft(countdowns)
	response.Countdowns = countdowns

	return response, nil
}

func calendarYearBounds(year int) (string, string) {
	return fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year)
}
