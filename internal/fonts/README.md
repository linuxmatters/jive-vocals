# Fallback font

This font has the Chinese, Japanese and Korean letters that the
[interface fonts](../desktop/fonts/README.md) lack.

| File | Source | Licence |
| --- | --- | --- |
| `NotoSansCJK-VF.otf.ttc.gz` | [Noto Sans CJK](https://github.com/notofonts/noto-cjk/releases/tag/Sans2.004) 2.004, copyright 2014-2021 Adobe | [SIL Open Font License 1.1](NotoSansCJK-OFL.txt) |

The file is the unmodified variable font that Guigui ships in
`basicwidget/cjkfont`. Vocals does not import that package, because it unpacks the
font at every start and adds it to every window, which moves the text in buttons.
