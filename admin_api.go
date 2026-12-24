package tonkagonewsletter

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/i18n"
)

const apiPrefix = "/admin/plugins/newsletter/api"

// apiHandler is one endpoint; its result is sent as JSON.
type apiHandler func(s *service, access bundle.Access, r *http.Request) (any, error)

// newAPI builds the admin API of the bundle. The plugin guard of the
// host already checked session, CSRF token and newsletters.manage.
func (b *newsletterBundle) newAPI() http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, handler apiHandler) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" "+apiPrefix+path, func(w http.ResponseWriter, r *http.Request) {
			service, err := b.service()
			if err != nil {
				writeError(w, r, err)
				return
			}
			access, err := b.boundHost().AccessFromRequest(r)
			if err != nil {
				writeError(w, r, bundle.ErrForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			result, err := handler(service, access.ForSitePermission(permissionManage), r)
			if err != nil {
				writeError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, result)
		})
	}
	route("GET /documents", b.apiDocuments)
	route("POST /profiles", apiProfiles)
	route("POST /preview", apiPreview)
	route("GET /campaigns", apiCampaigns)
	route("POST /campaigns", apiStart)
	route("GET /campaigns/{id}", apiCampaign)
	route("POST /campaigns/{id}/{action}", apiChange)
	route("POST /campaigns/{id}/deliveries/{delivery}/retry", apiRetry)
	route("GET /settings", apiSettings)
	route("PUT /settings", apiSaveSettings)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// writeError uses the error envelope of the core admin API.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := http.StatusInternalServerError, "internal", "Internal error."
	switch {
	case errors.Is(err, bundle.ErrForbidden):
		status, code, message = http.StatusForbidden, "forbidden", "Access denied."
	case errors.Is(err, bundle.ErrNotFound):
		status, code, message = http.StatusNotFound, "not_found", "Not found."
	case errors.Is(err, bundle.ErrConflict):
		status, code, message = http.StatusConflict, "conflict", messageAfter(err, bundle.ErrConflict)
	case errors.Is(err, bundle.ErrInvalid):
		status, code, message = http.StatusBadRequest, "bad_request", messageAfter(err, bundle.ErrInvalid)
	case errors.Is(err, errNoHost):
		status, code, message = http.StatusServiceUnavailable, "unavailable", "Newsletter unavailable."
	default:
		slog.ErrorContext(r.Context(), "newsletter request failed", "error", err)
	}
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": i18n.Format(bundle.Translator(r)(message), map[string]any{"max": maxHourlyLimit})}})
}

// messageAfter cuts the technical prefix up to the sentinel text.
func messageAfter(err, sentinel error) string {
	if _, message, found := strings.Cut(err.Error(), sentinel.Error()+": "); found {
		if _, ok := adminLabels[message]; ok {
			return message
		}
	}
	if errors.Is(sentinel, bundle.ErrConflict) {
		return "Please reload and try again."
	}
	return "Invalid request."
}

func readJSON(r *http.Request, target any) error {
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		return invalid("Invalid JSON.")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		return 0, bundle.ErrNotFound
	}
	return id, nil
}

// apiDocuments lists the e-mail documents for the pickers.
func (b *newsletterBundle) apiDocuments(_ *service, access bundle.Access, r *http.Request) (any, error) {
	page, err := b.boundHost().ListDocuments(r.Context(), access, bundle.DocumentFilter{Type: "email", PerPage: 500})
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(page.Items))
	for _, document := range page.Items {
		list = append(list, map[string]any{"id": document.ID, "path": document.Path, "published": document.Published})
	}
	return list, nil
}

func apiPreview(s *service, access bundle.Access, r *http.Request) (any, error) {
	var chosen selection
	if err := readJSON(r, &chosen); err != nil {
		return nil, err
	}
	audience, _, err := s.preview(r.Context(), access, chosen)
	if err != nil {
		return nil, err
	}
	fingerprint, err := audience.fingerprint()
	if err != nil {
		return nil, err
	}
	recipients := make([]map[string]any, 0, len(audience.Recipients))
	for _, person := range audience.Recipients {
		recipients = append(recipients, map[string]any{"object_id": person.Object.ID, "path": person.Object.Path, "email": person.Email})
	}
	if audience.Excluded == nil {
		audience.Excluded = []objectRef{}
	}
	if audience.Duplicates == nil {
		audience.Duplicates = []duplicate{}
	}
	settings, err := s.store.Settings(r.Context(), s.defaultLimit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"site_id": audience.SiteID, "fingerprint": fingerprint, "recipients": recipients,
		"excluded": audience.Excluded, "duplicates": audience.Duplicates, "hourly_limit": settings.HourlyLimit,
	}, nil
}

func apiStart(s *service, access bundle.Access, r *http.Request) (any, error) {
	var request struct {
		selection
		Fingerprint string     `json:"fingerprint"`
		SendAt      *time.Time `json:"send_at"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	id, err := s.start(r.Context(), access, request.selection, request.Fingerprint, request.SendAt)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id}, nil
}

func apiCampaigns(s *service, access bundle.Access, r *http.Request) (any, error) {
	var documentID int64
	if raw := r.URL.Query().Get("document"); raw != "" {
		var err error
		if documentID, err = strconv.ParseInt(raw, 10, 64); err != nil || documentID < 1 {
			return nil, invalid("Invalid document ID.")
		}
	}
	return s.campaigns(r.Context(), access, documentID)
}

func apiCampaign(s *service, access bundle.Access, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	item, err := s.campaign(r.Context(), access, id, false)
	if err != nil {
		return nil, err
	}
	deliveries, err := s.deliveries(r.Context(), access, id)
	if err != nil {
		return nil, err
	}
	for _, d := range deliveries {
		for i, a := range d.Attempts {
			if a.Error != "" {
				label := "Delivery failed."
				if a.Status == "unknown" {
					label = "Delivery status unknown."
				}
				d.Attempts[i].Error = bundle.Translator(r)(label)
			}
		}
	}
	return struct {
		campaign
		Deliveries []delivery `json:"deliveries"`
	}{*item, deliveries}, nil
}

func apiChange(s *service, access bundle.Access, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	var request struct {
		SendAt *time.Time `json:"send_at"`
	}
	if r.PathValue("action") == "schedule" {
		if err := readJSON(r, &request); err != nil {
			return nil, err
		}
	}
	if err := s.change(r.Context(), access, id, r.PathValue("action"), request.SendAt); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func apiRetry(s *service, access bundle.Access, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	deliveryID, err := pathID(r, "delivery")
	if err != nil {
		return nil, err
	}
	var request struct {
		AcknowledgeDuplicate bool `json:"acknowledge_duplicate"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	if err := s.retry(r.Context(), access, id, deliveryID, request.AcknowledgeDuplicate); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func settingsResponse(s *service, r *http.Request) (any, error) {
	settings, err := s.store.Settings(r.Context(), s.defaultLimit)
	if err != nil {
		return nil, err
	}
	queue, err := s.queueState(r.Context(), settings)
	if err != nil {
		return nil, err
	}
	return map[string]any{"settings": settings, "queue": queue}, nil
}

func apiSettings(s *service, access bundle.Access, r *http.Request) (any, error) {
	return settingsResponse(s, r)
}

func apiSaveSettings(s *service, access bundle.Access, r *http.Request) (any, error) {
	if !access.HasSite(permissionManage, 0) {
		return nil, bundle.ErrForbidden
	}
	var settings Settings
	if err := readJSON(r, &settings); err != nil {
		return nil, err
	}
	if err := settings.validate(); err != nil {
		return nil, err
	}
	if err := s.store.SaveSettings(r.Context(), settings); err != nil {
		return nil, err
	}
	return settingsResponse(s, r)
}
