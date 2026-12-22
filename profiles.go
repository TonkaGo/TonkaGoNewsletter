package tonkagonewsletter

import (
	"context"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"net/http"
)

func (s *service) preferred(ctx context.Context, id int64) (string, error) {
	var key string
	err := s.store.db.QueryRow(ctx, `SELECT COALESCE((SELECT profile FROM newsletter_mail_profiles WHERE site_id=$1),'')`, id).Scan(&key)
	return key, err
}

func (s *service) routeProfile(ctx context.Context, access bundle.Access, siteID int64, choice string) (string, error) {
	h, ok := s.host.(bundle.MailProfileHost)
	if !ok {
		if choice != "" {
			return "", bundle.ErrForbidden
		}
		return "", nil
	}
	if choice == "" {
		var err error
		choice, err = s.preferred(ctx, siteID)
		if err != nil {
			return "", err
		}
	}
	if choice == "@site" {
		choice = ""
	}
	key, err := h.MailProfile(ctx, access, siteID, choice)
	if err != nil {
		return "", bundle.ErrForbidden
	}
	return key, nil
}

func apiProfiles(s *service, access bundle.Access, r *http.Request) (any, error) {
	var req struct {
		DocumentID int64   `json:"document_id"`
		Save       *string `json:"save"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	ctx := r.Context()
	doc, err := s.host.MailDocument(ctx, access, req.DocumentID)
	if err != nil || doc == nil || !access.HasSite(permissionManage, doc.SiteID) {
		return nil, bundle.ErrForbidden
	}
	if err = s.may(ctx, access, bundle.KindDocument, doc.Path, bundle.RightView, bundle.RightPublish); err != nil {
		return nil, err
	}
	h, ok := s.host.(bundle.MailProfileHost)
	if !ok {
		return map[string]any{"profiles": []string{}}, nil
	}
	names, err := h.MailProfiles(ctx, access, doc.SiteID)
	if err != nil {
		return nil, err
	}
	if req.Save != nil {
		if !access.IsAdmin() {
			return nil, bundle.ErrForbidden
		}
		if _, err = h.MailProfile(ctx, access, doc.SiteID, *req.Save); err != nil {
			return nil, bundle.ErrForbidden
		}
		_, err = s.store.db.Exec(ctx, `INSERT INTO newsletter_mail_profiles(site_id,profile) VALUES($1,$2) ON CONFLICT(site_id) DO UPDATE SET profile=EXCLUDED.profile`, doc.SiteID, *req.Save)
		if err != nil {
			return nil, err
		}
	}
	current, err := s.preferred(ctx, doc.SiteID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"profiles": names, "current": current, "admin": access.IsAdmin()}, nil
}

func (s *service) dispatchAccess(ctx context.Context, item claimed) (bundle.Access, bool) {
	h, ok := s.host.(bundle.MailProfileHost)
	if !ok {
		return bundle.Access{}, item.Profile == ""
	}
	access, err := h.UserAccess(ctx, item.OwnerID)
	if err != nil || !access.HasSite(permissionManage, item.SiteID) || item.DocumentID == nil {
		return bundle.Access{}, false
	}
	profile, err := h.MailProfile(ctx, access, item.SiteID, item.Profile)
	if err != nil || profile != item.Profile {
		return bundle.Access{}, false
	}
	doc, err := s.host.MailDocument(ctx, access, *item.DocumentID)
	if err != nil || doc == nil || doc.SiteID != item.SiteID || !doc.Published || s.may(ctx, access, bundle.KindDocument, doc.Path, bundle.RightView, bundle.RightPublish) != nil {
		return bundle.Access{}, false
	}
	return access, true
}
