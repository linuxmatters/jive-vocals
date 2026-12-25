# Jive Vocals documentation

Jive Vocals turns raw spoken-word microphone recordings into broadcast-ready audio at -16 LUFS / -1 dBTP. It is a desktop application on Linux and macOS, and a terminal command everywhere.

[Install Jive Vocals](https://github.com/linuxmatters/jive-vocals#install), then read [Usage](Usage) for the window, quality ratings, analysis-only mode, and diagnostics.

## How it works

- [Pipeline](Pipeline): four-pass overview, Pass 2 filter chain, voice-activity detection, adaptive tuning, and linear loudness normalisation.
- [Inspiration](Inspiration): the classic broadcast hardware lessons that shaped the quality bar.
- [Levelator Comparison](Levelator-Comparison): primary-source technical comparison between The Levelator and Jive Vocals.

## Reference

- [Audio Metrics Reference](Audio-Metrics-Reference): objective definitions, FFmpeg computations, units, and external loudness standards.
- [Normalisation Tuning](Normalisation-Tuning): corpus-derived limiter and `loudnorm` constants and engine bounds.
- [Development](Development): building from source, Tailor integration, and bounded worker execution.
