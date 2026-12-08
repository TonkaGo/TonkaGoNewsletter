package tonkagonewsletter

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tonkago/tonkago"
)

func TestBundleImplementsContract(t *testing.T) {
	var _ tonkago.Bundle = Bundle()
	bundle := Bundle()
	if bundle.Manifest().Key != "newsletter" {
		t.Fatalf("key = %q", bundle.Manifest().Key)
	}
	if len(bundle.Manifest().Navigation) != 4 {
		t.Fatalf("navigation = %+v", bundle.Manifest().Navigation)
	}
}

func TestAdminHandlerRendersFeature(t *testing.T) {
	handler := Bundle().AdminHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/newsletter/recipients", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Empfängerauswahl") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/newsletter/queue", nil))
	if !strings.Contains(recorder.Body.String(), "Warteschlange") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}
