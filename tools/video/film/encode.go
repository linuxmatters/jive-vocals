package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
)

// encode writes H.264 High in limited-range BT.709 with AAC, which every browser plays.
// The index goes first, so that the film starts before the download ends.
func encode(path, sound string, pictures <-chan chan *image.RGBA) error {
	cmd := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", width, height), "-r", fmt.Sprint(fps), "-i", "-",
		"-i", sound,
		"-vf", "scale=out_color_matrix=bt709:out_range=tv:flags=accurate_rnd,format=yuv420p",
		"-c:v", "libx264", "-preset", "slow", "-crf", "23", "-tune", "animation", "-profile:v", "high", "-g", "120",
		"-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-map_metadata", "-1", "-metadata", "title=Jive Vocals",
		"-movflags", "+faststart", path)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for ready := range pictures {
		if _, err := in.Write((<-ready).Pix); err != nil {
			return err
		}
	}
	if err := in.Close(); err != nil {
		return err
	}
	return cmd.Wait()
}
