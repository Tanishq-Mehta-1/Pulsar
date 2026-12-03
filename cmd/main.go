package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	archive "pulsar/internal"
	"strconv"
	"strings"
)

var errInvalidExtractUsage = errors.New("invalid extract usage")

func main() {
	if len(os.Args) < 2 {
		handle_invalid("")
		return
	}

	//profiling
	// f, err := os.Create("cpu.prof")
	// if err != nil {
	// 	panic(err)
	// }
	// defer f.Close()

	// if err := pprof.StartCPUProfile(f); err != nil {
	// 	panic(err)
	// }
	// defer pprof.StopCPUProfile()

	arguments := os.Args[1:]

	if arguments[0] == "help" {
		command := ""
		if len(arguments) > 1 {
			command = arguments[1]
		}
		handle_invalid(command)
		return
	}

	if len(arguments) < 2 {
		handle_invalid("")
		return
	}

	switch arguments[0] {

	case "list":
		archivePath := arguments[1]

		if err := list(archivePath); err != nil {
			log.Fatal(fmt.Errorf("PLSR::%w", err))
		}

	case "extract":
		archivePath := arguments[1]
		outputDir, numWorkers, targets, err := parseExtractArgs(arguments[2:])
		if err != nil {
			if errors.Is(err, errInvalidExtractUsage) {
				handle_invalid(arguments[0])
				return
			}
			log.Fatal(fmt.Errorf("PLSR::EXTRACT::%w", err))
		}

		if err := extract(archivePath, outputDir, numWorkers, targets); err != nil {
			log.Fatal(fmt.Errorf("PLSR::%w", err))
		}

	case "create":
		if len(arguments) <= 2 {
			handle_invalid(arguments[0])
			return
		}
		archivePath := arguments[1]

		var dirs, files []string
		numWorkers := 0
		outputDir := ""
		version := 2
		chunkSize := 4096 //default 4MB
		codec := "zstd"
		preset := archive.Default
		takingFiles := true

		for i, n := 2, len(arguments); i < n; i++ {
			arg := arguments[i]

			if arg == "--workers" && i+1 < n {
				takingFiles = false
				var err error
				numWorkers, err = strconv.Atoi(arguments[i+1])
				if err != nil {
					log.Fatal(fmt.Errorf("PLSR::CREATE::%w", err))
				}

				if numWorkers < 0 {
					log.Fatal(fmt.Errorf("PLSR::EXTRACT::invalid numWorkers: %d", numWorkers))
				}

				i++
			} else if arg == "-o" && i+1 < n {
				takingFiles = false
				outputDir = arguments[i+1]
				i++
			} else if arg == "-v" && i+1 < n {
				takingFiles = false
				var err error
				version, err = strconv.Atoi(arguments[i+1])
				if err != nil {
					log.Fatal(fmt.Errorf("PLSR::CREATE::%w", err))
				}
				i++
			} else if arg == "--codec" && i+1 < n {
				takingFiles = false
				codec = arguments[i+1]
				i++
			} else if arg == "--preset" && i+1 < n {
				takingFiles = false
				switch arguments[i+1] {
				case "balanced":
					preset = archive.Default
				case "max":
					preset = archive.BestCompression
				case "fast":
					preset = archive.BestSpeed
				default:
					log.Fatal(fmt.Errorf("PLSR::CREATE::invalid preset value: %s", arguments[i+1]))
				}

				i++
			} else if arg == "--chunk-size" && i+1 < n {
				takingFiles = false
				var err error
				chunkSize, err = strconv.Atoi(arguments[i+1])

				if chunkSize < 0 {
					log.Fatal(fmt.Errorf("PLSR::CREATE::invalid chunk size: %d", chunkSize))
				}

				if err != nil {
					log.Fatal(fmt.Errorf("PLSR::CREATE::%w", err))
				}

				i++
			} else {
				if !takingFiles {
					handle_invalid(arguments[0])
					return
				}

				var err error
				if files, dirs, err = processArg(arg, files, dirs); err != nil {
					log.Fatal(fmt.Errorf("PLSR::CREATE::%w", err))
				}
			}
		}

		if err := create(archivePath, files, dirs, outputDir, version, numWorkers, uint32(chunkSize), codec, preset); err != nil {
			log.Fatal(fmt.Errorf("PLSR::%w", err))
		}

	case "info":

		if len(arguments) != 2 {
			handle_invalid("info")
			return
		}

		info, err := getArchiveInfo(arguments[1])
		if err != nil {
			log.Fatal(fmt.Errorf("PLSR::%w", err))
		}

		printArchiveInfo(info)

	default:
		handle_invalid(arguments[0])
	}
}

func parseExtractArgs(args []string) (outputDir string, numWorkers int, targets []string, err error) {
	for i, n := 0, len(args); i < n; i++ {
		arg := args[i]

		if arg == "-o" {
			if i+1 >= n {
				return "", 0, nil, errInvalidExtractUsage
			}
			outputDir = args[i+1]
			i++
		} else if arg == "--workers" {
			if i+1 >= n {
				return "", 0, nil, errInvalidExtractUsage
			}
			numWorkers, err = strconv.Atoi(args[i+1])
			if err != nil {
				return "", 0, nil, err
			}
			if numWorkers < 0 {
				return "", 0, nil, fmt.Errorf("invalid worker count: %d", numWorkers)
			}
			i++
		} else if arg == "--" {
			targets = append(targets, args[i+1:]...)
			break
		} else if strings.HasPrefix(arg, "-") {
			return "", 0, nil, errInvalidExtractUsage
		} else {
			targets = append(targets, arg)
		}
	}
	return outputDir, numWorkers, targets, nil
}
