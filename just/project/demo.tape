# Terminal demo for Jive Vocals (recorded with ntrecord via `just record`)
Output /tmp/jive-vocals-demo.mp4

Require jive-vocals

Set Shell "/bin/sh"
Set FontFamily "Fira Code"
Set FontSize 14
Set Columns 116
Set Rows 42
Set Padding 16
Set Framerate 8
Set TypingSpeed 40ms
Set Theme "Catppuccin Mocha"
Set CursorBlink false

Hide
Type 'PS1="$ " && cd "${JIVE_VOCALS_DEMO_DIR:-.}" && clear'
Enter
Sleep 200ms
Show

Sleep 400ms
Type "jive-vocals --headless LMP-81s-mark.flac LMP-81s-martin.flac LMP-81s-popey.flac"
Enter
Sleep 7s
Screenshot pages/demo-still.png
Wait+Screen@90s /3 complete/
Sleep 2.5s
