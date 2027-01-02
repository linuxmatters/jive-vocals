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
  opens. With only a Wayland socket, use the terminal, because the window would crash.
- On macOS, use the terminal in an SSH session, and when no screen is awake.
- In the terminal, a command without files still prints the usage and exits with 1.
- `--headless` with files behaves exactly as `jive-vocals` with files did before the
  desktop existed.

## Workspaces

There are two workspaces, **Analyse** and **Polish**. Both show the same recordings.

- Each recording has one lane across the whole window. All lanes show at once and
  share the height, so three recordings fit in the smallest window. More than three
  scroll when the pictures become too low.
- A lane has the name and the rating above, the sound in the middle, and the numbers
  below. Nothing shows only for a selected recording.
- The sound is a waveform above a spectrogram. In a low lane, the spectrogram is
  behind the waveform. Vocals reads both from the audio file, in memory.
- Raw sound has cool colours and finished sound has warm ones. The scales are the
  same for every recording, before and after, so a person can compare them.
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

- A light crosses the sound as the analysis reads it. The part that is not read yet
  has no colour. A level meter runs below.
- When a recording finishes, its bars show which parts are louder than the gate
  threshold, as speech, and which are room tone. A legend names the two colours
  when there is room.
- The numbers are the input gain with its advice, loudness, true peak, voice above
  noise, dynamics and sibilance, each on its scale. The rating is the Recording stars.
- Beside the name, the lane says what improves the next recording, in the order to
  follow it. The advice comes from the same measurements as the stars, so the two
  agree. A tooltip gives the reasons. A tall lane has the advice below the numbers.

### Polish

Polish runs all four passes and writes the processed audio and its report.

- During a run, the raw sound moves to the left half of the lane, with the light of
  the current pass. The right half shows the four passes as a ring, the name of the
  pass, the elapsed time, the speed, and a level meter that holds its peak.
- The filter chain is a row of eight lights: Downmix, High-pass, Low-pass, Denoise,
  Gate, Compressor, De-esser and Limiter. A light comes on when Vocals sets the
  filter, and shows the value that it chose. A filter that is off says so.
- When a recording finishes, the finished sound appears in the right half, beside the
  raw sound. Loudness, true peak, dynamics, noise floor and voice above noise move
  from their old value to the new one. Each half has its own stars.
- The noise floor of a quiet recording rises, because the whole recording becomes
  louder. Voice above noise shows the improvement, so always show the two together.

### Finished files

When the first recording finishes, a folder button appears in the top bar of Polish,
and on Linux also a handle. They always give all the finished files.

- The person drags the handle to another program, such as Studio, which opens a new
  project with the files. The two applications share no code and no data. The handle
  uses the drag protocol that X11 programs share, so it works with others too.
- A card with the finished sound follows the pointer. It becomes bright over a
  program that takes the files. A check mark on the handle confirms the drop, and Esc
  cancels it.
- The handle glows twice for each new file.
- The folder button opens the file manager. It is also the way for the keyboard, and
  for macOS, where Vocals has no handle.

### Copied report

A button in each finished lane copies the results of that recording, in both
workspaces.

- The text is Markdown in the interface language. It starts with the ratings and the
  advice for the next recording. The measurements follow, and after Polish the
  filters.
- It uses lists and no tables, because a chat shows tables badly.
- It goes only to the clipboard. The report files stay without ratings and
  advice.
- A check mark replaces the icon for two seconds.

## Interface rules

### Layout

- Follow Studio: the workspaces on the left of the top bar, the main action in the
  centre, and Help and **Quit** at the far right.
- Support 1024 × 640, 1280 × 820 and 1640 × 940. The window opens at 1280 × 820.
- Put an action beside the item that it changes, and an error beside the action that
  failed.
- With no recordings, the whole window is the place to drop them. Three voices rise
  once behind it, away from the text.
- The only setting is the interface language. It follows the desktop until the
  person chooses another.

### Colour and text

- Use Catppuccin Mocha in dark mode and Latte in light mode. Follow the desktop, and
  change with it while Vocals runs. Without a preference, use dark.
- Take every colour from one palette file, with the same roles as Studio. Progress
  and finished sound use the gradient from mauve through pink to peach. Raw sound uses
  blue, sapphire and teal.
- Use Work Sans for the interface, and Fira Code for measurements and file names.
- Graphics need a contrast of 3:1 and small text needs 4.5:1, in both themes. Never
  use colour or movement as the only way to give information.

### Motion

- Motion shows real data. Every level, waveform and percentage comes from the
  processor.
- The processor reports in uneven steps. The light, the ring, the percentage and the
  level follow those reports smoothly, at most about half a second behind, and across the
  passes without a jump. They never pass the real value.
- The filters do not report how much they change the sound at each moment. Never
  draw a value that suggests it. The sparks on the filter chain show only that the
  filters work.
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
language list shows the flag of each language beside its name, in its own letters.
The first choice follows the desktop, and has a globe.

Reports, run records, file names and the terminal interface are in English only. The
interface language never enters a file. A label that the processor supplies in
English, such as a rating or gain advice, needs an interface text of its own.

## Checking a screen

- Check the three window sizes in both themes. No text may overlap or lose its end.
- Check German at 1024 × 640, and one of Chinese, Japanese or Korean.
- Use every control with the keyboard.
- Use the public `LMP-81s` clips for screenshots. Never publish another recording,
  its name or its measurements.
