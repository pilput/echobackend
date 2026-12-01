package portfolio

import (
	"context"
	"echobackend/internal/platform/market"
	"log/slog"
	"sort"
	"sync"
	"time"
)

const (
	calendarDateFormat = "2006-01-02"

	rightIssueSyncInterval  = 12 * time.Hour
	rightIssueRetryInterval = 15 * time.Minute
	rightIssueSyncTimeout   = 20 * time.Second
)

// CorporateActionService fetches dividend, RUPS and right issue events for
// IDX stocks and persists them in Postgres.
type CorporateActionService interface {
	GetCalendar(ctx context.Context, userID string, year, month int) (*CorporateActionCalendarResponse, error)
}

type corporateActionService struct {
	idxClient market.CorporateActionClient // RapidAPI IDX (IDX stocks)
	repo      CorporateActionRepository

	// rightIssueMu is held during a sync so concurrent requests share it.
	rightIssueMu       sync.Mutex
	nextRightIssueSync time.Time
}

// NewCorporateActionService creates the service.
func NewCorporateActionService(
	idxClient market.CorporateActionClient,
	repo CorporateActionRepository,
) CorporateActionService {
	return &corporateActionService{
		idxClient: idxClient,
		repo:      repo,
	}
}

// GetCalendar returns corporate actions (dividend, RUPS and right issue) for the given month.
//
// Right issues are refreshed separately (see syncRightIssues). Results are
// persisted in Postgres. If the month already has stored dividends or RUPS,
// they are served directly without calling IDX again. Otherwise IDX is
// queried, the results are upserted, and the freshly stored rows are
// returned. Individual API errors are swallowed (fail-open) so that a
// partial result is always returned.
func (s *corporateActionService) GetCalendar(ctx context.Context, _ string, year, month int) (*CorporateActionCalendarResponse, error) {
	if month < 1 || month > 12 {
		month = int(time.Now().Month())
	}

	from := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, -1)

	s.syncRightIssues(ctx)

	cached := false
	if s.repo != nil {
		exists, err := s.repo.ExistsInRange(ctx, from, to)
		if err == nil {
			cached = exists
		}
	}

	if !cached && s.idxClient != nil {
		idxActions, _ := s.idxClient.GetCorporateActions(ctx, from, to)
		if len(idxActions) > 0 && s.repo != nil {
			_ = s.repo.UpsertMany(ctx, toCorporateActionRows(idxActions))
		}
	}

	var stored []CorporateAction
	if s.repo != nil {
		stored, _ = s.repo.FindByDateRange(ctx, from, to)
	}

	sort.Slice(stored, func(i, j int) bool {
		return stored[i].EventDate.Before(stored[j].EventDate)
	})

	responses := make([]CorporateActionResponse, 0, len(stored))
	for _, a := range stored {
		r := CorporateActionResponse{
			Symbol:   a.Symbol,
			Name:     a.Name,
			Type:     a.Type,
			Date:     a.EventDate.Format(calendarDateFormat),
			Currency: a.Currency,
			Note:     a.Note,
			Market:   a.Market,
			Amount:   a.Amount,
		}
		if a.CumDate != nil {
			cs := a.CumDate.Format(calendarDateFormat)
			r.CumDate = &cs
		}
		if a.RecDate != nil {
			rs := a.RecDate.Format(calendarDateFormat)
			r.RecDate = &rs
		}
		if a.PayDate != nil {
			ps := a.PayDate.Format(calendarDateFormat)
			r.PayDate = &ps
		}
		responses = append(responses, r)
	}

	return &CorporateActionCalendarResponse{
		From:    from.Format(calendarDateFormat),
		To:      to.Format(calendarDateFormat),
		Total:   len(responses),
		Cached:  cached,
		Actions: responses,
	}, nil
}

// syncRightIssues refreshes all right issues at most once per interval (sooner
// after a failure). Their endpoint ignores the date range, so one call covers
// every month. Fail-open: errors are logged and stored rows are still served.
func (s *corporateActionService) syncRightIssues(ctx context.Context) {
	if s.idxClient == nil || s.repo == nil {
		return
	}

	s.rightIssueMu.Lock()
	defer s.rightIssueMu.Unlock()
	now := time.Now()
	if now.Before(s.nextRightIssueSync) {
		return
	}

	// A client disconnecting must not abort the shared sync.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rightIssueSyncTimeout)
	defer cancel()

	actions, err := s.idxClient.GetRightIssues(ctx, now.AddDate(-1, 0, 0), now.AddDate(1, 0, 0))
	if err == nil {
		err = s.repo.UpsertMany(ctx, toCorporateActionRows(actions))
	}
	if err != nil {
		slog.WarnContext(ctx, "right issue sync failed; will retry later", "error", err)
		s.nextRightIssueSync = time.Now().Add(rightIssueRetryInterval)
		return
	}
	s.nextRightIssueSync = time.Now().Add(rightIssueSyncInterval)
}

func toCorporateActionRows(actions []market.CorporateAction) []CorporateAction {
	rows := make([]CorporateAction, 0, len(actions))
	for _, a := range actions {
		rows = append(rows, CorporateAction{
			Symbol:    a.Symbol,
			Name:      a.Name,
			Type:      string(a.Type),
			EventDate: a.Date,
			CumDate:   a.CumDate,
			RecDate:   a.RecDate,
			PayDate:   a.PayDate,
			Amount:    a.Amount,
			Currency:  a.Currency,
			Note:      a.Note,
			Market:    a.Market,
		})
	}
	return rows
}
