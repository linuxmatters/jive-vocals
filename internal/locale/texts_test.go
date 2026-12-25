package locale

import (
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A translation that loses a place loses a fact on the screen, for example the
// name of the file that Vocals could not read.
func TestTranslationsKeepPlaces(t *testing.T) {
	read := func(file string) map[string]map[string]string {
		data, err := texts.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(file, err)
		}
		all := map[string]map[string]string{}
		for id, value := range raw {
			var forms map[string]string
			if err := json.Unmarshal(value, &forms); err != nil {
				var text string
				if err := json.Unmarshal(value, &text); err != nil {
					t.Fatal(file, id, err)
				}
				forms = map[string]string{"other": text}
			}
			delete(forms, "description")
			delete(forms, "hash")
			all[id] = forms
		}
		return all
	}
	places := func(text string) []string {
		found := regexp.MustCompile(`{{[^}]*}}`).FindAllString(text, -1)
		slices.Sort(found)
		return found
	}
	english := read("texts/active.en.json")
	files, err := texts.ReadDir("texts")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		translation := read(path.Join("texts", file.Name()))
		for _, id := range slices.Sorted(maps.Keys(translation)) {
			for form, text := range translation[id] {
				got, want := places(text), places(english[id]["other"])
				// The form for one thing can say the number in words.
				if len(translation[id]) > 1 && form == "one" && !slices.Contains(got, "{{.Count}}") {
					want = slices.DeleteFunc(want, func(place string) bool { return place == "{{.Count}}" })
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %s (%s) has the places %s, but the English text has %s",
						file.Name(), id, form, strings.Join(got, " "), strings.Join(want, " "))
				}
			}
		}
	}
}
