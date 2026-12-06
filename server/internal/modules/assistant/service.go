package assistant

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Messages (Spanish, for the person). None of them includes the text.
const (
	msgEmptyText   = "Escribe qué quieres apuntar."
	msgLongText    = "El texto no puede tener más de 500 caracteres."
	msgUnavailable = "El asistente no está disponible ahora mismo"
	msgBusy        = "El asistente está ocupado, prueba en unos segundos"
	msgTimeout     = "El asistente ha tardado demasiado"
	msgPersonLimit = "Has usado mucho el asistente; prueba dentro de unos minutos."
	msgHouseLimit  = "En esta casa se ha usado mucho el asistente; prueba dentro de un rato."
	msgNoTargets   = "Activa la lista de la compra, el calendario o las tareas para usar el asistente."
)

// targets are the modules the assistant creates in, in a fixed order.
var targets = []string{shopping.ID, calendar.ID, chores.ID}

// Service is the assistant logic; handlers are thin (routes.go). One per
// process: its gate and limits are global.
type Service struct {
	engine  *Engine // nil: not configured
	timeout time.Duration
	now     func() time.Time
	gate    *gate
	limits  *limiter

	// health caches the engine's last health check (healthTTL), so /status
	// cannot hammer the engine.
	healthMu sync.Mutex
	healthAt time.Time
	healthOK bool

	shopping shopping.Service
	calendar calendar.Service
	chores   chores.Service
}

// NewService validates the options and builds the Service.
func NewService(o Options) (*Service, error) {
	base, err := checkURL(o.URL)
	if err != nil {
		return nil, err
	}
	s := &Service{
		timeout:  o.Timeout,
		now:      o.Now,
		gate:     newGate(),
		limits:   newLimiter(),
		shopping: shopping.NewService(),
		calendar: calendar.NewService(),
		chores:   chores.NewService(),
	}
	if s.timeout == 0 {
		s.timeout = DefaultTimeout
	}
	if s.now == nil {
		s.now = time.Now
	}
	if base != "" {
		s.engine = newEngine(base)
	}
	return s, nil
}

// Status is the answer of GET /status.
type Status struct {
	// Available: the engine is configured, up and with the model loaded.
	Available bool `json:"available"`
	// Busy: another proposal is running now.
	Busy bool `json:"busy"`
	// Modules are the target modules enabled in the household.
	Modules []string `json:"modules"`
}

// Status tells whether the assistant can be used in the household.
func (s *Service) Status(ctx context.Context, app core.App, house string) (Status, error) {
	mods, err := enabledTargets(app, house)
	if err != nil {
		return Status{}, err
	}
	st := Status{Busy: s.gate.busy(), Modules: mods}
	st.Available = s.healthy(ctx)
	return st, nil
}

// healthTTL is how long an engine health check is reused.
const healthTTL = 10 * time.Second

// healthy reports whether the engine answers its health check, reusing the
// last result for healthTTL. A failed check is a normal state (engine down or
// loading), not an error.
func (s *Service) healthy(ctx context.Context) bool {
	if s.engine == nil {
		return false
	}
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	now := time.Now()
	if !s.healthAt.IsZero() && now.Sub(s.healthAt) < healthTTL {
		return s.healthOK
	}
	s.healthOK = s.engine.Health(ctx) == nil
	s.healthAt = now
	return s.healthOK
}

// enabledTargets are the target modules enabled in the household.
func enabledTargets(app core.App, house string) ([]string, error) {
	out := []string{}
	for _, id := range targets {
		on, err := hubcore.ModuleEnabled(app, house, id)
		if err != nil {
			return nil, err
		}
		if on {
			out = append(out, id)
		}
	}
	return out, nil
}

// checkText validates the sentence (400).
func checkText(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return apis.NewBadRequestError(msgEmptyText, nil)
	case utf8.RuneCountInString(text) > MaxText:
		return apis.NewBadRequestError(msgLongText, nil)
	}
	return nil
}

// Propose asks the model and returns resolved cards; it saves nothing.
// The caller (the route) already checked the actor's membership and that
// the assistant is enabled. text is only held in memory.
func (s *Service) Propose(ctx context.Context, app core.App, house, actorID, text string) (Proposal, error) {
	if err := checkText(text); err != nil {
		return Proposal{}, err
	}
	if s.engine == nil {
		return Proposal{}, apis.NewApiError(http.StatusServiceUnavailable, msgUnavailable, nil)
	}
	mods, err := enabledTargets(app, house)
	if err != nil {
		return Proposal{}, err
	}
	if len(mods) == 0 {
		return Proposal{}, apis.NewBadRequestError(msgNoTargets, nil)
	}
	if !s.gate.tryAcquire() {
		return Proposal{}, apis.NewApiError(http.StatusServiceUnavailable, msgBusy, nil)
	}
	defer s.gate.release()
	switch s.limits.take(actorID, house, s.now()) {
	case limitPerson:
		return Proposal{}, apis.NewTooManyRequestsError(msgPersonLimit, nil)
	case limitHouse:
		return Proposal{}, apis.NewTooManyRequestsError(msgHouseLimit, nil)
	}
	h, err := s.household(app, house, actorID, mods)
	if err != nil {
		return Proposal{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	content, err := s.engine.Complete(ctx, SystemPrompt(), RenderUser(h, text))
	switch {
	case errors.Is(err, ErrTimeout):
		return Proposal{}, apis.NewApiError(http.StatusGatewayTimeout, msgTimeout, nil)
	case errors.Is(err, ErrUnavailable):
		app.Logger().Warn("assistant: engine unavailable", "reason", err.Error())
		return Proposal{}, apis.NewApiError(http.StatusServiceUnavailable, msgUnavailable, nil)
	case errors.Is(err, ErrBadAnswer):
		// Nothing usable: like an answer that does not validate (CA-5).
		app.Logger().Warn("assistant: unusable engine answer", "reason", err.Error())
		content = ""
	case err != nil:
		return Proposal{}, err
	}
	return BuildProposal(content, text, h, s.now()), nil
}

// household loads what the prompt and the resolution need, only of house.
func (s *Service) household(app core.App, house, actorID string, mods []string) (Household, error) {
	rec, err := app.FindRecordById("households", house)
	if err != nil {
		return Household{}, err
	}
	loc, err := time.LoadLocation(rec.GetString("timezone"))
	if err != nil {
		return Household{}, err
	}
	members, err := householdMembers(app, house)
	if err != nil {
		return Household{}, err
	}
	h := Household{Location: loc, ActorID: actorID, Members: members, Modules: map[string]bool{}}
	for _, id := range mods {
		h.Modules[id] = true
	}
	if h.Modules[shopping.ID] {
		lists, err := s.shopping.Lists(app, house, actorID)
		if err != nil {
			return Household{}, err
		}
		for _, l := range lists {
			h.Lists = append(h.Lists, List{ID: l.ID, Name: l.Name, IsDefault: l.IsDefault})
		}
	}
	return h, nil
}

// householdMembers are the members of house with their user name and
// nickname there.
func householdMembers(app core.App, house string) ([]Member, error) {
	ms, err := app.FindAllRecords("memberships", dbx.HashExp{"household": house})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.GetString("user")
	}
	users, err := app.FindRecordsByIds("users", ids)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(users))
	for _, u := range users {
		names[u.Id] = u.GetString("name")
	}
	out := make([]Member, 0, len(ms))
	for _, m := range ms {
		id := m.GetString("user")
		out = append(out, Member{ID: id, Name: names[id], Nickname: m.GetString("nickname")})
	}
	// A stable order: the same household gives the same prompt.
	slices.SortFunc(out, func(a, b Member) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}
