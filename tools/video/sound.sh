#!/usr/bin/env bash
# Mix DIR/art/film.wav: the music, and one sentence of martin.flac before and after Vocals.
# The voice keeps its true level in both, so nothing here changes how loud it is.
#   sound.sh DIR
set -euo pipefail
U=$1
v="atrim=20.72:25.86,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=mono,afade=t=in:d=0.03,afade=t=out:st=5.04:d=0.1,pan=stereo|c0=c0|c1=c0"
# The first bar of the music is quiet and thin, with hiss, as a raw recording is.
ffmpeg -v error -y -i "$U/art/film-funk.wav" -i "$U/ab/martin.flac" -i "$U/ab/martin-LUFS-16-processed.flac" \
  -f lavfi -i "anoisesrc=color=pink:amplitude=0.035:duration=1.98:sample_rate=48000:seed=7" -filter_complex "
  [0]volume=-8dB,asplit[m1][m2];
  [m1]atrim=0:2,highpass=f=350,lowpass=f=3200,volume=-10dB[raw];
  [3]pan=stereo|c0=c0|c1=c0,afade=t=out:st=1.9:d=0.08,apad,atrim=0:2[hiss];
  [raw][hiss]amix=inputs=2:normalize=0:duration=first[b1];
  [m2]atrim=2:42,asetpts=PTS-STARTPTS[b2];
  [b1][b2]concat=n=2:v=0:a=1[music];
  [1]$v,adelay=20900:all=1[before];
  [2]$v,adelay=26400:all=1[after];
  [music][before][after]amix=inputs=3:normalize=0:duration=first,atrim=0:42[out]" \
  -map "[out]" -ar 48000 -c:a pcm_s16le "$U/art/film.wav"
