package main

import (
	"errors"
	"fmt"
	"os"
	archive "pulsar/internal"
	"strconv"
	"strings"
)

var version = "dev"

var (
	errHelpRequested       = errors.New("help requested")
	errInvalidExtractUsage = errors.New("invalid extract usage")
	errInvalidCreateUsage  = errors.New("invalid create usage")
)

type createOptions struct {
	archivePath string
	files       []string
	dirs        []string
	outputDir   string
	version     int
	numWorkers  int
	chunkSize   uint32
	codec       string
	preset      archive.CompressionMethod
	quiet       bool
}

type extractOptions struct {
	outputDir  string
	numWorkers int
	targets    []string
	quiet      bool
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) int {
	if len(arguments) == 0 {
		handle_invalid("")
		return 2
	}

	switch arguments[0] {
	case "-h", "--help", "help":
		command := ""
		if len(arguments) > 1 {
			command = arguments[1]
		}
		handle_invalid(command)
		return 0

	case "-V", "--version", "version":
		fmt.Printf("plsr %s\n", version)
		return 0
	}

	if len(arguments) < 2 {
		handle_invalid(arguments[0])
		return 2
	}

	switch arguments[0] {
	case "list":
		if arguments[1] == "-h" || arguments[1] == "--help" {
			handle_invalid("list")
			return 0
		}
		if len(arguments) != 2 {
			handle_invalid("list")
			return 2
		}
		if err := list(arguments[1]); err != nil {
			printError(cleanError(err))
			return 1
		}

	case "extract":
		if arguments[1] == "-h" || arguments[1] == "--help" {
			handle_invalid("extract")
			return 0
		}
		opts, err := parseExtractArgs(arguments[2:])
		if err != nil {
			if errors.Is(err, errHelpRequested) {
				handle_invalid("extract")
				return 0
			}
			if errors.Is(err, errInvalidExtractUsage) {
				handle_invalid("extract")
				return 2
			}
			printError(cleanError(err))
			return 1
		}

		if err := extract(arguments[1], opts.outputDir, opts.numWorkers, opts.targets, opts.quiet); err != nil {
			printError(cleanError(err))
			return 1
		}

	case "create":
		if arguments[1] == "-h" || arguments[1] == "--help" {
			handle_invalid("create")
			return 0
		}
		opts, err := parseCreateArgs(arguments[1], arguments[2:])
		if err != nil {
			if errors.Is(err, errHelpRequested) {
				handle_invalid("create")
				return 0
			}
			if errors.Is(err, errInvalidCreateUsage) {
				handle_invalid("create")
				return 2
			}
			printError(cleanError(err))
			return 1
		}

		if err := create(opts.archivePath, opts.files, opts.dirs, opts.outputDir, opts.version, opts.numWorkers, opts.chunkSize, opts.codec, opts.preset, opts.quiet); err != nil {
			printError(cleanError(err))
			return 1
		}

	case "info":
		if arguments[1] == "-h" || arguments[1] == "--help" {
			handle_invalid("info")
			return 0
		}
		if len(arguments) != 2 {
			handle_invalid("info")
			return 2
		}

		info, err := getArchiveInfo(arguments[1])
		if err != nil {
			printError(cleanError(err))
			return 1
		}

		printArchiveInfo(info)

	case "completion":
		if arguments[1] == "-h" || arguments[1] == "--help" {
			handle_invalid("completion")
			return 0
		}
		if len(arguments) != 2 {
			handle_invalid("completion")
			return 2
		}
		if err := printCompletion(arguments[1]); err != nil {
			printError(err)
			return 2
		}

	default:
		handle_invalid(arguments[0])
		return 2
	}

	return 0
}

func splitFlagValue(arg string) (flag string, val string, hasVal bool) {
	if idx := strings.IndexByte(arg, '='); idx != -1 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

func nextFlagValue(args []string, i *int, inlineVal string, hasInline bool, usageErr error) (string, error) {
	if hasInline {
		if inlineVal == "" {
			return "", usageErr
		}
		return inlineVal, nil
	}
	if *i+1 >= len(args) {
		return "", usageErr
	}
	*i++
	return args[*i], nil
}

func parseExtractArgs(args []string) (extractOptions, error) {
	var opts extractOptions

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.targets = append(opts.targets, args[i+1:]...)
			break
		}

		flagName, inlineVal, hasInline := splitFlagValue(arg)
		switch flagName {
		case "-h", "--help":
			return opts, errHelpRequested
		case "-q", "--quiet":
			if hasInline {
				return opts, errInvalidExtractUsage
			}
			opts.quiet = true
		case "-o":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidExtractUsage)
			if err != nil {
				return opts, err
			}
			opts.outputDir = val
		case "--workers":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidExtractUsage)
			if err != nil {
				return opts, err
			}
			n, err := strconv.Atoi(val)
			if err != nil {
				return opts, err
			}
			if n < 0 {
				return opts, fmt.Errorf("invalid worker count: %d", n)
			}
			opts.numWorkers = n
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, errInvalidExtractUsage
			}
			opts.targets = append(opts.targets, arg)
		}
	}

	return opts, nil
}

func parseCreateArgs(archivePath string, args []string) (createOptions, error) {
	opts := createOptions{
		archivePath: archivePath,
		version:     2,
		chunkSize:   4096,
		codec:       "zstd",
		preset:      archive.Default,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			for _, inputPath := range args[i+1:] {
				var err error
				if opts.files, opts.dirs, err = processArg(inputPath, opts.files, opts.dirs); err != nil {
					return opts, err
				}
			}
			break
		}

		flagName, inlineVal, hasInline := splitFlagValue(arg)
		switch flagName {
		case "-h", "--help":
			return opts, errHelpRequested
		case "-q", "--quiet":
			if hasInline {
				return opts, errInvalidCreateUsage
			}
			opts.quiet = true
		case "-o":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			opts.outputDir = val
		case "-v":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			v, err := strconv.Atoi(val)
			if err != nil {
				return opts, err
			}
			opts.version = v
		case "--workers":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			n, err := strconv.Atoi(val)
			if err != nil {
				return opts, err
			}
			if n < 0 {
				return opts, fmt.Errorf("invalid worker count: %d", n)
			}
			opts.numWorkers = n
		case "--codec":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			opts.codec = val
		case "--preset":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			switch val {
			case "balanced":
				opts.preset = archive.Default
			case "max":
				opts.preset = archive.BestCompression
			case "fast":
				opts.preset = archive.BestSpeed
			default:
				return opts, fmt.Errorf("invalid preset value: %s (expected fast, balanced, or max)", val)
			}
		case "--chunk-size":
			val, err := nextFlagValue(args, &i, inlineVal, hasInline, errInvalidCreateUsage)
			if err != nil {
				return opts, err
			}
			cs, err := strconv.Atoi(val)
			if err != nil {
				return opts, err
			}
			if cs < 0 {
				return opts, fmt.Errorf("invalid chunk size: %d", cs)
			}
			opts.chunkSize = uint32(cs)
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, errInvalidCreateUsage
			}
			var err error
			if opts.files, opts.dirs, err = processArg(arg, opts.files, opts.dirs); err != nil {
				return opts, err
			}
		}
	}

	if len(opts.files) == 0 && len(opts.dirs) == 0 {
		return opts, errInvalidCreateUsage
	}

	return opts, nil
}

func cleanError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, prefix := range []string{
		"PLSR::", "CREATE::", "EXTRACT::", "INFO::",
		"WRITERV1::", "WRITERV2::", "READER::", "WORKER::",
		"COMPRESS::", "DECOMPRESS::", "CODEC::",
	} {
		msg = strings.ReplaceAll(msg, prefix, "")
	}
	return errors.New(strings.TrimSpace(msg))
}
