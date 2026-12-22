package tonkagonewsletter

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

func TestUntrustedValidationDetail(t *testing.T) {
	for status, cause := range map[int]error{400: bundle.ErrInvalid, 409: bundle.ErrConflict} {
		w := httptest.NewRecorder()
		writeError(w, httptest.NewRequest("GET", "/", nil), fmt.Errorf("%w: private database detail", cause))
		if w.Code != status || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
