package main

import (
	"context"
	"errors"
	"os"

	"github.com/open-ships/n2k"
)

// A source describes what the operator chose. Keep that identity separate
// from temporary paths used to read gzip files or the embedded sample.
type trafficSource struct {
	kind, value, format string
}

func (s trafficSource) offline() bool { return s.kind == "file" || s.kind == "sample" }

func (s trafficSource) activeDiscovery() bool {
	return s.kind == "interface" || s.kind == "usb" || s.kind == "tcp"
}

func (s trafficSource) args() []string {
	args := []string{"--" + s.kind}
	if s.kind != "sample" {
		args = append(args, s.value)
	}
	if s.kind == "tcp" || s.kind == "udp" {
		args = append(args, "--format", s.format)
	}
	return args
}

func (parsed parsedCommand) trafficSource() (trafficSource, error) {
	s := trafficSource{format: parsed.stringValue("format")}
	const sources = "exactly one source is required: --interface, --usb, --file, --sample, --tcp, or --udp"
	for _, kind := range []string{"file", "interface", "usb", "tcp", "udp"} {
		if value := parsed.stringValue(kind); value != "" {
			if s.kind != "" {
				return s, errors.New(sources)
			}
			s.kind, s.value = kind, value
		}
	}
	if parsed.spec.name == "replay" && len(parsed.positionals) == 1 {
		if s.kind != "" {
			return s, errors.New("pass a capture either positionally or with --file, not both")
		}
		s.kind, s.value = "file", parsed.positionals[0]
	}
	if parsed.boolValue("sample") {
		if s.kind != "" {
			return s, errors.New("--sample cannot be combined with another source")
		}
		s.kind = "sample"
	}
	if s.kind == "" {
		if parsed.spec.name == "replay" {
			return s, errors.New("choose a candump capture path or --sample")
		}
		return s, errors.New(sources)
	}
	return s, nil
}

func (s trafficSource) open(ctx context.Context, timing bool) (n2k.Option, func(), error) {
	cleanup := func() {}
	if s.offline() {
		var opts []n2k.FileOption
		if timing {
			opts = append(opts, n2k.OriginalTiming())
		}
		if s.kind == "sample" {
			path, err := sampleCapture()
			if err != nil {
				return nil, cleanup, err
			}
			return n2k.File(path, opts...), func() { _ = os.Remove(path) }, nil
		}
		path, cleanup, err := prepareCapture(ctx, s.value)
		if err != nil {
			return nil, cleanup, err
		}
		return n2k.File(path, opts...), cleanup, nil
	}
	if timing {
		return nil, cleanup, errors.New("--timing only applies to --file or --sample")
	}
	switch s.kind {
	case "interface":
		return n2k.CAN(s.value), cleanup, nil
	case "usb":
		return n2k.USB(s.value), cleanup, nil
	case "tcp", "udp":
		stream, err := streamFormat(s.format)
		if err != nil {
			return nil, cleanup, err
		}
		if s.kind == "tcp" {
			if err := addressValidator("TCP")(s.value); err != nil {
				return nil, cleanup, err
			}
			return n2k.TCP(s.value, stream), cleanup, nil
		}
		if err := addressValidator("UDP")(s.value); err != nil {
			return nil, cleanup, err
		}
		return n2k.UDP(s.value, stream), cleanup, nil
	default:
		return nil, cleanup, errors.New("choose a traffic source")
	}
}
