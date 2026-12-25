package desktop

import (
	"cmp"
	"image"
	"os"
	"path/filepath"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// interfaceLanguage is the choice for this computer. It never enters a report.
type interfaceLanguage struct {
	choice  string // Empty for the language of the desktop.
	desktop string
}

// languagePicker is a button with the list of interface languages.
type languagePicker struct {
	button tipped
	menu   bw.PopupMenu[int]
	rows   guigui.WidgetSlice[*languageRow]
}

func interfaceLanguagePath() (string, error) {
	root, err := os.UserConfigDir()
	return filepath.Join(root, "jive-vocals", "interface-language"), err
}

// begin finds the languages of the computer. Guigui knows the language of the
// desktop only while it runs.
func (v *interfaceLanguage) begin(c *guigui.Context) {
	v.desktop = "en"
	for _, tag := range c.AppendLocales(nil) {
		base, _ := tag.Base()
		if _, ok := locale.Find(base.String()); ok {
			v.desktop = base.String()
			break
		}
	}
	if path, err := interfaceLanguagePath(); err == nil {
		data, _ := os.ReadFile(path)
		if _, ok := locale.Find(string(data)); ok {
			v.choice = string(data)
		}
	}
	locale.Use(v.code())
}

func (v *interfaceLanguage) code() string { return cmp.Or(v.choice, v.desktop) }

func (v *interfaceLanguage) choose(code string) error {
	v.choice = code
	locale.Use(v.code())
	path, err := interfaceLanguagePath()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}
	if err == nil {
		err = os.WriteFile(path, []byte(code), 0o600)
	}
	return err
}

func (p *languagePicker) build(v *app, a *guigui.ChildAdder) {
	p.button.glyph = "language"
	v.addTipped(a, &p.button, locale.Say(i18n.Message{ID: "interface-language", Other: "Interface language"}), func() { p.menu.SetOpen(true) })
	a.AddWidget(&p.menu)
	p.rows.SetLen(len(locale.Languages) + 1)
	items := make([]bw.PopupMenuItem[int], p.rows.Len())
	items[0].Checked = v.speaks.choice == ""
	p.rows.At(0).text.SetValue(locale.Say(i18n.Message{
		ID:          "same-as-the-desktop",
		Description: "The first choice in the list of interface languages.",
		Other:       "Same as the desktop",
	}))
	for i, language := range locale.Languages {
		name := language.Name
		if language.Draft {
			name = facts(name, locale.Say(i18n.Message{
				ID:          "translation-draft",
				Description: "After the name of a language. No speaker of that language has checked the translation.",
				Other:       "Draft",
			}))
		}
		row := p.rows.At(i + 1)
		row.text.SetValue(name)
		if p.menu.IsOpen() { // Unpack a font only for an open list.
			row.font = family(language.Code)
		}
		items[i+1].Checked, items[i+1].Value = v.speaks.choice == language.Code, i+1
	}
	for i := range items {
		items[i].Text, items[i].Content = p.rows.At(i).text.Value(), p.rows.At(i)
	}
	p.menu.SetItems(items)
	p.menu.OnItemSelected(func(_ *guigui.Context, i int) {
		code := ""
		if i > 0 {
			code = locale.Languages[i-1].Code
		}
		if err := v.speaks.choose(code); err != nil {
			v.report("", i18n.Message{
				ID:    "interface-language-not-saved",
				Other: "Interface language not saved: {{.Error}}",
			}, err)
		}
	})
}

func (p *languagePicker) place(l *guigui.ChildLayouter, button image.Rectangle) {
	l.LayoutWidget(&p.menu, image.Rectangle{Min: image.Pt(button.Min.X, button.Max.Y+button.Dy()/8), Max: button.Max})
}

// languageRow writes the name of a language in the letters of that language.
type languageRow struct {
	guigui.DefaultWidget
	text bw.Text
	font *bw.FontFamily
}

func (r *languageRow) Build(c *guigui.Context, a *guigui.ChildAdder) error {
	c.SetPassthrough(r, true)
	a.AddWidget(&r.text)
	r.text.SetVerticalAlign(bw.VerticalAlignMiddle)
	return nil
}

func (r *languageRow) style(s *bw.TextStyle) {
	if r.font != nil {
		s.SetFontFamily(r.font)
	}
	r.text.SetBaseStyle(s)
}

func (r *languageRow) Measure(c *guigui.Context, _ guigui.Constraints) image.Point {
	u := bw.UnitSize(c)
	r.style(&bw.TextStyle{})
	return image.Pt(r.text.Measure(c, guigui.Constraints{}).X+u, 9*u/8)
}

func (r *languageRow) Layout(c *guigui.Context, b *guigui.WidgetBounds, l *guigui.ChildLayouter) {
	v, _ := c.Env(r, bw.EnvKeyListItemColorType)
	state, _ := v.(bw.ListItemColorType)
	var style bw.TextStyle
	if clr := state.TextColor(c); clr != nil {
		style.SetColor(clr)
	}
	r.style(&style)
	rect := b.Bounds()
	rect.Min.X += bw.UnitSize(c) / 2
	l.LayoutWidget(&r.text, rect)
}
