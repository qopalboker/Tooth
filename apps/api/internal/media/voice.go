package media

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	audioWebM        = "audio/webm"
	audioMP4         = "audio/mp4"
	maxVoiceDuration = 5 * time.Minute
)

var ErrVoiceTooLong = errors.New("voice_too_long")
var errMediaTool = errors.New("media tool unavailable or timed out")

func mediaCommand(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"LC_ALL=C", "LD_LIBRARY_PATH=" + os.Getenv("LD_LIBRARY_PATH")}
	return cmd
}

func inspectUpload(ctx context.Context, file *os.File) (string, *int, error) {
	contentType, err := sniffContent(file)
	if err != nil {
		return "", nil, err
	}
	var demuxer, audioType, codec string
	switch contentType {
	case "video/webm":
		demuxer, audioType, codec = "matroska", audioWebM, "opus"
	case "video/mp4":
		demuxer, audioType, codec = "mov", audioMP4, "aac"
	default:
		return contentType, nil, nil
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	input := []string{"-v", "error", "-protocol_whitelist", "file", "-f", demuxer, "-i", file.Name()}
	output, err := mediaCommand(ctx, "ffprobe", append(input, "-show_entries",
		"stream=codec_type,codec_name,sample_rate:stream_disposition=attached_pic", "-of", "json")...).Output()
	if err != nil {
		return "", nil, probeError(ctx, err)
	}
	var info struct {
		Streams []struct {
			Kind        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			SampleRate  string `json:"sample_rate"`
			Disposition struct {
				AttachedPicture int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(output, &info); err != nil {
		return "", nil, ErrUnsupported
	}
	for _, stream := range info.Streams {
		if stream.Kind == "video" && stream.Disposition.AttachedPicture == 0 {
			return contentType, nil, nil
		}
	}
	if len(info.Streams) != 1 || info.Streams[0].Kind != "audio" || info.Streams[0].Codec != codec {
		return "", nil, ErrUnsupported
	}
	if audioType == audioWebM && !hasWebMDocType(file) {
		return "", nil, ErrUnsupported
	}
	sampleRate, err := strconv.ParseInt(info.Streams[0].SampleRate, 10, 32)
	if err != nil || sampleRate <= 0 {
		return "", nil, ErrUnsupported
	}
	duration, err := probeVoiceDuration(ctx, input, sampleRate, audioType == audioMP4)
	if err != nil {
		return "", nil, err
	}
	millis := int((duration + time.Millisecond - 1) / time.Millisecond)
	return audioType, &millis, nil
}

// The Matroska demuxer also accepts MKV. Check the EBML DocType for voice.
func hasWebMDocType(file *os.File) bool {
	reader := bufio.NewReader(io.NewSectionReader(file, 4, MaxBytes-4))
	length, err := readEBMLInteger(reader, true)
	if err != nil || length > uint64(MaxBytes-4) {
		return false
	}
	header := bufio.NewReader(io.LimitReader(reader, int64(length)))
	for {
		id, err := readEBMLInteger(header, false)
		if err != nil {
			return false
		}
		size, err := readEBMLInteger(header, true)
		if err != nil || size > length {
			return false
		}
		if id == 0x4282 {
			var docType [4]byte
			if size != uint64(len(docType)) {
				return false
			}
			_, err := io.ReadFull(header, docType[:])
			return err == nil && string(docType[:]) == "webm"
		}
		if _, err := io.CopyN(io.Discard, header, int64(size)); err != nil {
			return false
		}
	}
}

func readEBMLInteger(reader *bufio.Reader, size bool) (uint64, error) {
	first, err := reader.ReadByte()
	if err != nil || first == 0 {
		return 0, ErrUnsupported
	}
	width := bits.LeadingZeros8(first)
	if size {
		first &= 0xff >> (width + 1)
	}
	value := uint64(first)
	for range width {
		byteValue, err := reader.ReadByte()
		if err != nil {
			return 0, err
		}
		value = value<<8 | uint64(byteValue)
	}
	return value, nil
}

func probeError(ctx context.Context, err error) error {
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) {
		return ErrUnsupported
	}
	return errMediaTool
}

// Use decoded samples and their presentation timestamps. A MediaRecorder WebM
// can omit duration metadata, and the uploader can set container metadata freely.
func probeVoiceDuration(ctx context.Context, input []string, sampleRate int64, aac bool) (time.Duration, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := mediaCommand(ctx, "ffprobe", append(input, "-err_detect", "explode", "-select_streams", "a:0",
		"-show_entries", "frame=best_effort_timestamp_time,nb_samples,pkt_duration_time,duration_time", "-of", "compact=p=0")...)
	var decodeError errorOutput
	cmd.Stderr = &decodeError
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, errMediaTool
	}
	if err := cmd.Start(); err != nil {
		return 0, errMediaTool
	}
	duration, measureErr := measureVoiceDuration(stdout, sampleRate, aac)
	if measureErr != nil {
		cancel()
		_ = cmd.Wait()
		return 0, measureErr
	}
	if err := cmd.Wait(); err != nil {
		return 0, probeError(ctx, err)
	}
	if decodeError {
		return 0, ErrUnsupported
	}
	return duration, nil
}

type errorOutput bool

func (output *errorOutput) Write(p []byte) (int, error) {
	*output = true
	return len(p), nil
}

type voiceFrame struct {
	stamp, packetDuration time.Duration
	samples               int64
}

func measureVoiceDuration(frames io.Reader, sampleRate int64, aac bool) (time.Duration, error) {
	var samples int64
	var origin, first, last time.Duration
	timestampPrecision := time.Millisecond
	if aac {
		timestampPrecision = time.Microsecond
	}
	add := func(frame voiceFrame) bool {
		if samples == 0 {
			origin = frame.stamp
		}
		low, high := min(origin, frame.stamp), max(origin, frame.stamp)
		if uint64(high)-uint64(low) > uint64(maxVoiceDuration+timestampPrecision) {
			return false
		}
		stamp := frame.stamp - origin
		end := stamp + time.Duration(frame.samples*int64(time.Second)/sampleRate)
		first, last = min(first, stamp), max(last, end)
		samples += frame.samples
		// WebM millisecond timestamps and ffprobe's decimal timestamps are rounded.
		return samples <= int64(maxVoiceDuration/time.Second)*sampleRate && last-first <= maxVoiceDuration+timestampPrecision
	}
	var lastFrame voiceFrame
	scanner := bufio.NewScanner(frames)
	for scanner.Scan() {
		frame, err := readVoiceFrame(scanner.Text())
		if err != nil {
			return 0, err
		}
		if frame.samples == 0 {
			continue // ffprobe can emit side-data-only lines.
		}
		if lastFrame.samples != 0 && !add(lastFrame) {
			return 0, ErrVoiceTooLong
		}
		lastFrame = frame
	}
	if scanner.Err() != nil || lastFrame.samples == 0 {
		return 0, ErrUnsupported
	}
	// A final AAC packet can explicitly trim encoder padding in the container.
	// Only the last packet can reduce the measured decoded sample count.
	if aac && lastFrame.packetDuration > 0 && lastFrame.packetDuration < time.Duration(lastFrame.samples*int64(time.Second)/sampleRate) {
		lastFrame.samples = max(1, (int64(lastFrame.packetDuration)*sampleRate+int64(time.Second)/2)/int64(time.Second))
	}
	if !add(lastFrame) {
		return 0, ErrVoiceTooLong
	}
	return max(min(last-first, maxVoiceDuration), time.Duration(samples*int64(time.Second)/sampleRate)), nil
}

func readVoiceFrame(line string) (voiceFrame, error) {
	var frame voiceFrame
	var hasTimestamp bool
	for _, field := range strings.Split(line, "|") {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "best_effort_timestamp_time":
			parsed, err := time.ParseDuration(value + "s")
			if err != nil {
				return voiceFrame{}, ErrUnsupported
			}
			frame.stamp, hasTimestamp = parsed, true
		case "nb_samples":
			count, err := strconv.ParseInt(value, 10, 32)
			if err != nil || count <= 0 {
				return voiceFrame{}, ErrUnsupported
			}
			frame.samples = count
		case "pkt_duration_time", "duration_time":
			if duration, err := time.ParseDuration(value + "s"); err == nil {
				frame.packetDuration = duration
			}
		}
	}
	if (frame.samples != 0) != hasTimestamp {
		return voiceFrame{}, ErrUnsupported
	}
	return frame, nil
}
