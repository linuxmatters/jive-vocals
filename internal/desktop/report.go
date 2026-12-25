package desktop

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/linuxmatters/jive-vocals/internal/pool"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/linuxmatters/jive-vocals/internal/report"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// A tip is one thing to do before the next recording, and the reason.
type tip struct{ what, why string }

// tips lists the advice in the order to follow it.
func tips(a processor.RecordingAdvice, s *pool.AdaptedSummary) []tip {
	var out []tip
	if a.Closer && s.HasSpeech && s.HasNoiseFloor {
		out = append(out, tip{
			locale.Say(i18n.Message{ID: "advice-closer", Other: "Speak closer to the microphone."}),
			locale.Say(i18n.Message{
				ID:          "advice-closer-why",
				Description: "The reason for \"Speak closer to the microphone.\" The level is how loud the recording is.",
				Other:       "Your voice is only {{.DB}} dB above the noise. Do this first, because it also changes the level.",
			}, locale.With{"DB": locale.Decimal(s.SeparationDB, 0)}),
		})
	}
	if a.Quieter && s.HasNoiseFloor {
		out = append(out, tip{
			locale.Say(i18n.Message{ID: "advice-quieter", Other: "Make the room quieter."}),
			locale.Say(i18n.Message{
				ID:          "advice-quieter-why",
				Description: "The reason for \"Make the room quieter.\" The noise floor is the level of the room without a voice.",
				Other:       "The noise floor is {{.DB}} dB. Close doors and windows, and switch off fans and other machines.",
			}, locale.With{"DB": locale.Decimal(s.NoiseFloorDB, 0)}),
		})
	}
	if g := a.Gain; g.Kind != processor.GainFine {
		size := locale.With{"DB": locale.Decimal(math.Abs(g.DeltaDB), 0)}
		t := tip{why: locale.Say(i18n.Message{
			ID:          "advice-gain-why",
			Description: "The reason to change the input gain. The peak is the highest level of the sound.",
			Other:       "The highest peak is {{.Peak}} dBTP. Aim for {{.Target}} dBTP.",
		}, locale.With{"Peak": locale.Decimal(g.InputTP, 1), "Target": locale.Decimal(processor.GainAdviceTargetTP, 0)})}
		if g.DeltaDB > 0 {
			t.what = locale.Say(i18n.Message{ID: "advice-gain-raise", Other: "Raise the input gain by about {{.DB}} dB."}, size)
		} else {
			t.what = locale.Say(i18n.Message{ID: "advice-gain-lower", Other: "Lower the input gain by about {{.DB}} dB."}, size)
		}
		if g.Kind == processor.GainClipping {
			t.why += " " + locale.Say(i18n.Message{ID: "advice-clipping", Other: "The loudest parts are cut off, and Vocals cannot fully repair them."})
		}
		out = append(out, t)
	}
	if a.Headroom {
		size := locale.With{"DB": locale.Decimal(-a.HeadroomDB, 0), "Peak": locale.Decimal(a.Gain.InputTP, 1)}
		out = append(out, tip{
			locale.Say(i18n.Message{
				ID:          "advice-headroom",
				Description: "Headroom is the distance between the highest peak and the level where the sound breaks up.",
				Other:       "For more headroom, lower the input gain by about {{.DB}} dB.",
			}, size),
			locale.Say(i18n.Message{
				ID:    "advice-headroom-why",
				Other: "The highest peak is {{.Peak}} dBTP, so a laugh or a shout can be cut off.",
			}, size),
		})
	}
	if a.Steadier {
		out = append(out, tip{
			locale.Say(i18n.Message{ID: "advice-steadier", Other: "Keep the same distance from the microphone."}),
			locale.Say(i18n.Message{
				ID:          "advice-steadier-why",
				Description: "The reason for \"Keep the same distance from the microphone.\"",
				Other:       "The difference between the quiet and the loud parts is {{.LU}} LU.",
			}, locale.With{"LU": locale.Decimal(s.InputLRA, 1)}),
		})
	}
	return out
}

// explained writes the advice with its reasons, one below the other.
func explained(advised []tip) string {
	if len(advised) == 0 {
		return noTips()
	}
	all := make([]string, len(advised))
	for i, t := range advised {
		all[i] = t.what + "\n" + t.why
	}
	return strings.Join(all, "\n\n")
}

func noTips() string {
	return locale.Say(i18n.Message{ID: "advice-none", Description: "Vocals has no advice, because the recording has no clear problem.", Other: "No problem stands out. Record the next one in the same way."})
}

// report writes the results of a recording for the clipboard, as Markdown in the
// language of the window. It has no tables, because a chat shows them badly.
func (r *recording) report(mode workspace, version string) string {
	var b strings.Builder
	line := func(format string, values ...any) { fmt.Fprintf(&b, format+"\n", values...) }
	section := func(m i18n.Message) { line("\n## %s\n", locale.Say(m)) }
	rated := func(m i18n.Message, stars int) {
		line("- %s: %s%s %s", locale.Say(m), strings.Repeat("★", stars), strings.Repeat("☆", 5-stars), rating(stars))
	}

	values, advice, stars := &r.analysis.values, r.analysis.advice, r.analysis.stars
	gauges, problem := measurements(&r.analysis), r.analysis.err
	file := report.AnalysisReportPath(r.path)
	title := i18n.Message{ID: "report-analysis", Description: "The title of a report. The name of a file follows.", Other: "Analysis of {{.File}}"}
	if mode == polishing {
		result := &r.polish.result
		values, advice, stars = &r.polish.chain, result.Advice, result.RecordingQuality.Stars
		gauges, problem = changes(&r.polish), r.polish.err
		file = strings.TrimSuffix(result.OutputPath, filepath.Ext(result.OutputPath)) + ".md"
		title = i18n.Message{ID: "report-polish", Description: "The title of a report about a recording that Vocals made better. The name of a file follows.", Other: "Polished recording {{.File}}"}
	}

	line("# %s\n", locale.Say(title, locale.With{"File": "`" + r.name() + "`"}))
	line("%s\n", r.about())
	rated(i18n.Message{ID: "recording-rating", Description: "The title of the star rating for the recording as it is, before Vocals changes the sound.", Other: "Recording"}, stars)
	if mode == polishing {
		rated(i18n.Message{ID: "processed-rating", Description: "The title of the star rating for the finished sound.", Other: "Processed"}, r.polish.result.Quality.Stars)
		line("- %s: `%s`", locale.Say(i18n.Message{ID: "finished-file", Description: "The name of the file with the finished sound follows.", Other: "Finished file"}), filepath.Base(r.polish.result.OutputPath))
	}

	section(i18n.Message{ID: "next-recording", Description: "The title above advice on how to record better.", Other: "For the next recording"})
	advised := tips(advice, values)
	for i, t := range advised {
		line("%d. **%s** %s", i+1, t.what, t.why)
	}
	if len(advised) == 0 {
		line("%s", noTips())
	}

	section(i18n.Message{ID: "measurements", Description: "The title above a list of measurements.", Other: "Measurements"})
	line("- %s: %s", locale.Say(inputGainText), gainAdvice(advice.Gain))
	for _, g := range gauges {
		line("- %s: %s", g.name, g.text())
	}
	if mode == polishing {
		section(i18n.Message{ID: "filters", Description: "The title above a list of audio filters and their settings.", Other: "Filters"})
		for _, l := range links(values) {
			if !l.on {
				l.value = locale.Say(filterOffText)
			}
			line("- %s: %s", l.name, l.value)
		}
	}
	line("")
	if problem == "" {
		line("%s", locale.Say(i18n.Message{
			ID:          "full-report",
			Description: "The name of a file goes in the text.",
			Other:       "Every measurement is in {{.File}}, beside the recording.",
		}, locale.With{"File": "`" + filepath.Base(file) + "`"}))
	}
	line("%s %s", appName, version)
	return b.String()
}

// text writes a measurement on one line, with its earlier value.
func (g gauge) text() string {
	if !g.known {
		return locale.Say(notMeasuredText)
	}
	value := g.value
	if value == "" {
		value = g.amount(g.to)
	}
	if g.hasFrom && !g.span {
		value = g.amount(g.from) + " → " + value
	}
	return value + " " + g.unit
}
