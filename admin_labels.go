package tonkagonewsletter

import (
	_ "embed"
	"encoding/json"
)

// Labels supplies editable Studio texts independently of site languages.
func (*newsletterBundle) Labels() map[string]map[string]string {
	out := map[string]map[string]string{"de": {}, "fr": {}, "it": {}, "es": {}}
	for key, row := range adminLabels {
		for i, lang := range []string{"de", "fr", "it", "es"} {
			out[lang][key] = row[i]
		}
	}
	return out
}

// English source -> German, French, Italian and Spanish.
//
//go:embed translations/studio.json
var adminLabelsJSON []byte

var adminLabels = func() map[string][4]string {
	var rows map[string][4]string
	if err := json.Unmarshal(adminLabelsJSON, &rows); err != nil {
		panic(err)
	}
	return rows
}()
