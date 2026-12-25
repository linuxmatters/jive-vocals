# Jive Vocals design

This document says what the desktop interface is for and the rules that it
follows. [Pipeline](../wiki/Pipeline.md) explains the audio processing, and
[AGENTS.md](../AGENTS.md) holds the rules for the code.

## Purpose

Jive Vocals turns raw voice recordings into broadcast-ready audio. The person who
uses it adds recordings and presses one button. They choose no settings.

- The desktop is the default. The terminal version stays for servers, scripts,
  corpus sweeps and Windows.
- Both versions use the same worker pool and write the same files.
- The interface shows what Vocals measured, what it does now and what improved.
- Jive Studio is the model for the look. The two applications stay separate, and
  code that both need is copied and adapted.

Vocals does not record, edit, mix, play or publish audio.

## Starting

| Command | Result |
| --- | --- |
| `jive-vocals` | Desktop, with an empty list |
| `jive-vocals a.flac b.flac` | Desktop, with the files in the list. Nothing starts |
| With `--headless`, `--analysis-only`, `--diagnostics` or `--debug` | Terminal |
| Without a usable display | Terminal |
| On Windows | Terminal |

- On Linux, the desktop needs an X11 server that accepts a connection, which
  includes XWayland. Connect to the server that `DISPLAY` names before the window
  opens. A Wayland socket alone is not enough, because Ebitengine then crashes.
- On macOS, use the terminal in an SSH session.
- In the terminal, a command without files still prints the usage and exits with 1.
- `--headless` with files behaves exactly as `jive-vocals` with files did before the
  desktop existed.

## Workspaces

There are two workspaces, **Analyse** and **Polish**. They share one list of
recordings.

- Add recordings by drag and drop, with the file chooser, or on the command line.
- A recording keeps its results in both workspaces until the person removes it.
- One run happens at a time. A recording that arrives during a run waits for the
  next one.
- Changing workspace never stops a run and never loses the selection or the
  scroll position.
- The files go beside the source recording, with the same names as from the
  terminal.

### Analyse

Analyse measures each recording and writes its analysis report. It never makes
audio.

- The waveform of a recording appears from left to right as the analysis reads it.
- The selected recording shows its whole waveform, with the speech and the room tone
  that Vocals chose marked on it and named.
- Under the waveform, which needs the whole width, are the Recording stars, the gain
  advice with its level gauge, and the measurements that the terminal shows.

### Polish

Polish runs all four passes and writes the processed audio and its report.

- Each recording shows the four passes, the current one, its progress, the elapsed
  time and the speed.
- The level meter moves smoothly and holds its peak.
- The filter chain is a row of eight stages: Downmix, High-pass, Low-pass, Denoise,
  Gate, Compressor, De-esser and Limiter. A stage lights when Vocals sets it, and
  shows the value that it chose. A stage that is off says so.
- When a recording finishes, loudness, true peak, dynamics and noise floor move from
  their old value to the new one. The waveforms before and after appear together,
  on the same scale, with the Recording and Processed stars.

## Interface rules

### Layout

- Follow Studio: the workspaces on the left of the top bar, the main action in the
  centre, and Help and **Quit** at the far right.
- Support 940 × 560, 1150 × 760 and 1640 × 940. The window opens at 1150 × 760.
- Put an action beside the item that it changes, and an error beside the action that
  failed.
- With no recordings, the whole window is the place to drop them.
- The only setting is the interface language. It follows the desktop until the
  person chooses another.

### Colour and text

- Use Catppuccin Mocha in dark mode and Latte in light mode. Follow the desktop, and
  change with it while Vocals runs. Without a preference, use dark.
- Take every colour from one palette file, with the same roles as Studio. Progress
  uses the gradient from mauve through pink to peach.
- Use Work Sans for the interface, and Fira Code for measurements and file names.
- Graphics need a contrast of 3:1 and small text needs 4.5:1, in both themes. Never
  use colour or movement as the only way to give information.

### Motion

- Motion shows real data. Every level, waveform and percentage comes from the
  processor.
- The filters do not report how much they change the sound at each moment. Never
  draw a value that suggests it.
- A long step without news shows that work continues, without inventing progress.
- When nothing runs and nothing eases to a new value, the window does not redraw.

### Keyboard

- Follow the shortcuts of the desktop: Control on Linux and Command on macOS.
- Make every control work with the keyboard and show its focus.

### Errors

- One failed recording never stops the others.
- Name the recording and the cause, and offer another try.
- **Quit** during a run asks first. Then it cancels the run, and the workers remove
  their temporary files.

## Languages

Vocals offers the 13 interface languages of Studio, with the same Go modules. The
translations are machine translations, and the language list marks each one as a
draft until a speaker has reviewed it.

Reports, run records, file names and the terminal interface are in English only. The
interface language never enters a file. A label that the processor supplies in
English, such as a rating or gain advice, needs an interface text of its own.

## Checking a screen

- Check the three window sizes in both themes. No text may overlap or lose its end.
- Check German at 940 × 560, and one of Chinese, Japanese or Korean.
- Use every control with the keyboard.
- Use the public `LMP-81s` clips for screenshots. Never publish another recording,
  its name or its measurements.
