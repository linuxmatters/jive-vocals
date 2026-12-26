# Tools

These programs make the film and the banners of the README. They have their own Go module, so the application does not get their dependencies, and `just build` does not build them. `just lint` does not check them.

Run them in the Nix shell. They also need `ffmpeg` with `libwebp` and `libx264`, `rsync` and `python3`.

## Hero banners

`hero` draws `pages/hero-dark.svg` and `pages/hero-light.svg` from 12 seconds of one recording, before and after Jive Vocals. Get the recording with `just fetch-corpus`, and process it with `./jive-vocals --headless`. The current banners come from these commands:

```sh
cd tools
go run ./hero ../pages ../testdata/LMP-74-martin.flac ../testdata/LMP-74-martin-LUFS-16-processed.flac 447.6 -34.0 -16.1
```

The last three values are the start in seconds, and the loudness of the whole file before and after. The report of Jive Vocals has both loudness values.

To find a good passage in other recordings, use `go run ./hero/find BEFORE AFTER [BEFORE AFTER ...]`.

## Film and pictures of the window

`video` runs a copy of the window with no display, follows a script, and records each frame. All the scripts use one work folder, `DIR`, outside the repository. Before you start, put these files in it:

- `DIR/rec/`: `mark.flac`, `martin.flac` and `popey.flac`, which are the three `LMP-81s-*` clips from `just fetch-testdata`. Use only these public clips for pictures of the window.
- `DIR/ab/`: `martin.flac` and `martin-LUFS-16-processed.flac`, the same clip before and after Jive Vocals.
- `DIR/art/`: an empty folder for the sound.

Then run the steps in this order, from the root of the repository:

```sh
tools/video/build.sh DIR                                     # The window and the driver.
tools/video/stills.sh DIR pages/screenshots                  # The pictures of the window.
tools/video/run.sh DIR final 1280 720 < tools/video/shots/film.txt   # The shots of the film.
(cd tools && go run ./video/tune FluidR3_GM2-2.sf2 DIR/art)  # The music. DIR must be absolute.
tools/video/sound.sh DIR                                     # The music with the voice.
tools/video/film.sh DIR jive-vocals.mp4                      # The film.
```

`film.sh DIR frame.png 6` writes the picture at 6 seconds to `frame-6.png`. The film uses the Poppins font from a copy of `jive-studio` next to this repository. Set `FONTS` to use a different folder.

`build.sh` changes the source of its own copy of the window. It stops when `chooser.go` or the scale in `app.go` is not as it expects.
