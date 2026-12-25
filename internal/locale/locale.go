// Package locale gives the texts of Vocals in the language of the interface.
// That language belongs to the person at this computer. A text from this
// package must never enter a report or a file name.
package locale

import (
	"embed"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/go-playground/locales"
	"github.com/go-playground/locales/de"
	"github.com/go-playground/locales/el"
	"github.com/go-playground/locales/en_GB"
	"github.com/go-playground/locales/es"
	"github.com/go-playground/locales/fr"
	"github.com/go-playground/locales/it"
	"github.com/go-playground/locales/ja"
	"github.com/go-playground/locales/ko"
	"github.com/go-playground/locales/nl"
	"github.com/go-playground/locales/pl"
	"github.com/go-playground/locales/pt_BR"
	"github.com/go-playground/locales/vi"
	"github.com/go-playground/locales/zh"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

// The texts folder holds one file for each language. The English file is only
// the source for translators, because the code holds the English texts.
//
//go:embed texts/*.json
var texts embed.FS

// With holds the values for the places in a text. Count is the number that
// selects the plural form.
type With map[string]any

type setting struct {
	texts *i18n.Localizer
	point string // The decimal separator.
}

var current atomic.Pointer[setting]

func init() { Use("en") }

// Language is a language of the interface.
type Language struct {
	Code  string
	Name  string // In the language itself.
	Draft bool   // No speaker has checked the translation.
	rules func() locales.Translator
}

// Languages is in the order of the names.
var Languages = []Language{
	{"de", "Deutsch", true, de.New},
	{"en", "English", false, en_GB.New},
	{"es", "Español", true, es.New},
	{"fr", "Français", true, fr.New},
	{"it", "Italiano", true, it.New},
	{"nl", "Nederlands", true, nl.New},
	{"pl", "Polski", true, pl.New},
	{"pt", "Português (Brasil)", true, pt_BR.New},
	{"vi", "Tiếng Việt", true, vi.New},
	{"el", "Ελληνικά", true, el.New},
	{"ko", "한국어", true, ko.New},
	{"ja", "日本語", true, ja.New},
	{"zh", "简体中文", true, zh.New},
}

// Find returns the language with this code.
func Find(code string) (Language, bool) {
	i := slices.IndexFunc(Languages, func(l Language) bool { return l.Code == code })
	if i < 0 {
		return Language{}, false
	}
	return Languages[i], true
}

// Use sets the language of the interface.
func Use(code string) {
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	if code != "en" {
		if _, err := bundle.LoadMessageFileFS(texts, "texts/active."+code+".json"); err != nil {
			panic(err) // The file is part of Vocals.
		}
	}
	l, _ := Find(code)
	current.Store(&setting{i18n.NewLocalizer(bundle, code), strings.Trim(l.rules().FmtNumber(0.5, 1), "05")})
}

// Say returns a text in the language of the interface, or the English text
// when that language does not have it.
func Say(m i18n.Message, values ...With) string {
	config := i18n.LocalizeConfig{DefaultMessage: &m}
	if len(values) != 0 {
		config.TemplateData = map[string]any(values[0])
		if n, ok := values[0]["Count"]; ok {
			config.PluralCount = n
		}
	}
	// The error reports a missing translation. The text is then the English one.
	text, _ := current.Load().texts.Localize(&config)
	return text
}

// Decimal writes a number with a fixed count of digits after the separator, or
// with the digits that it needs when digits is -1.
func Decimal(v float64, digits int) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', digits, 64), ".", current.Load().point, 1)
}
