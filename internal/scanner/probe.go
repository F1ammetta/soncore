package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"time"
)

// probeInfo is the subset of ffprobe output the scanner stores.
type probeInfo struct {
	DurationMS int64
	BitRate    int
	SampleRate int
	Channels   int
	BitDepth   int
	Codec      string
}

type ffprobeOutput struct {
	Streams []struct {
		CodecName        string `json:"codec_name"`
		SampleRate       string `json:"sample_rate"`
		Channels         int    `json:"channels"`
		BitsPerRawSample string `json:"bits_per_raw_sample"`
		BitRate          string `json:"bit_rate"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
}

// probeFile shells out to ffprobe for accurate duration/bitrate/format data.
// It is only called for new or changed files.
func probeFile(ctx context.Context, ffprobePath, path string) (probeInfo, error) {
	var info probeInfo

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "stream=codec_name,sample_rate,channels,bits_per_raw_sample,bit_rate:format=duration,bit_rate",
		"-of", "json",
		path)
	out, err := cmd.Output()
	if err != nil {
		return info, fmt.Errorf("ffprobe: %w", err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return info, fmt.Errorf("parse ffprobe output: %w", err)
	}

	if len(parsed.Streams) > 0 {
		s := parsed.Streams[0]
		info.Codec = s.CodecName
		info.SampleRate = atoi(s.SampleRate)
		info.Channels = s.Channels
		info.BitDepth = atoi(s.BitsPerRawSample)
		info.BitRate = atoi(s.BitRate)
	}
	if seconds, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil {
		info.DurationMS = int64(seconds * 1000)
	}
	if info.BitRate == 0 {
		info.BitRate = atoi(parsed.Format.BitRate)
	}
	return info, nil
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}
