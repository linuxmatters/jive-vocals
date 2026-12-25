# Quality ratings completion screenshot for README (captured with ntrecord via `just screenshot-ratings`)
Output /tmp/jive-vocals-quality-ratings.mp4

Require jive-vocals

Set Shell "/bin/sh"
Set FontFamily "Fira Code"
Set FontSize 14
Set Columns 48
Set Rows 39
Set Padding 16
Set Framerate 8
Set Theme "Catppuccin Mocha"
Set CursorBlink false

Hide
Type 'PS1="" && cd "${JIVE_VOCALS_DEMO_DIR:-.}" && clear && jive-vocals --headless LMP-81s-mark.flac LMP-81s-martin.flac LMP-81s-popey.flac && printf "\033[?25l" && sleep 5'
Enter
Wait+Screen@90s /3 complete/
Sleep 500ms
Show
Screenshot pages/quality-ratings.png
Sleep 200ms
