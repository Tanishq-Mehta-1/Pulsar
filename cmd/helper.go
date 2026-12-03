package main

import (
	"fmt"
	"os"
	"slices"
)

var commandDocs = map[string]string{
	"create": `Usage:
  plsr create <archive> <input...> [flags]

Description:
  Create a lossless .plsr archive from files and directories.
  Format v2 packs small files into shared chunks and splits large files across chunks for parallel compression and random access.

Flags:
  -o <dir>              Directory in which to create the archive (default: current directory)
  -v <1|2>              Archive format version: 1 (file-level) or 2 (chunked) (default: 2)
  --workers <n>         Number of compression workers (default: 0, auto-tuned)
  --chunk-size <KB>     Target chunk size in KB for v2 archives (default: 4096; 0 = dynamic)
  --codec <name>        Compression codec: zstd, deflate, stored (default: zstd)
  --preset <level>      Compression preset: fast, balanced, max (default: balanced)
  -q, --quiet           Suppress progress bar and summary output
  -h, --help            Show this help message

Examples:
  plsr create backup.plsr ./project
  plsr create backup.plsr ./project --codec zstd --chunk-size 8192 --workers 12
  plsr create backup.plsr ./project -v 1 --codec zstd --preset fast
  plsr create backup.plsr file1.txt file2.txt -o ./archives --preset max`,

	"extract": `Usage:
  plsr extract <archive> [paths...] [flags]

Description:
  Extract all or selected files and directories from an archive (auto-detects v1/v2 and codecs).
  When [paths...] are provided, only matching files and directory subtrees are extracted (v2 only decompresses touched chunks).

Flags:
  -o <dir>              Extraction destination (default: current directory)
  --workers <n>         Number of decompression workers (default: 0, auto-tuned)
  -q, --quiet           Suppress progress bar and summary output
  -h, --help            Show this help message

Examples:
  plsr extract backup.plsr
  plsr extract backup.plsr -o ./output
  plsr extract backup.plsr project/src/main.go project/docs/ -o ./output --workers 8`,

	"list": `Usage:
  plsr list <archive>

Description:
  Display the contents of an archive as a hierarchical tree.`,

	"info": `Usage:
  plsr info <archive>

Description:
  Display archive metadata, size savings, entry/chunk counts, codecs, and integrity status.`,

	"completion": `Usage:
  plsr completion <bash|zsh|fish>

Description:
  Generate shell completion scripts for bash, zsh, or fish.`,

	"version": `Usage:
  plsr version

Description:
  Print the plsr version.`,
}

func handle_invalid(command string) {
	if command == "" || command == "help" || command == "-h" || command == "--help" {
		fmt.Println(styleBold(os.Stdout, "Pulsar (plsr)") + " — Concurrent lossless file archiver")
		fmt.Println("\nUsage:\n  plsr <command> [arguments] [flags]")
		fmt.Println("\nCommands:")

		names := make([]string, 0, len(commandDocs))
		for name := range commandDocs {
			names = append(names, name)
		}
		slices.Sort(names)

		for _, name := range names {
			fmt.Printf("  %-12s\n", name)
		}

		fmt.Println("\nGlobal Flags:")
		fmt.Println("  -h, --help     Show help for plsr or a subcommand")
		fmt.Println("  -V, --version  Print version information")
		fmt.Println("\nRun 'plsr <command> --help' for command-specific details.")
		return
	}

	doc, exists := commandDocs[command]
	if !exists {
		fmt.Fprintf(os.Stderr, "%s unknown command %q\n\n", styleRed(os.Stderr, "error:"), command)
		handle_invalid("")
		return
	}

	fmt.Println(doc)
}

func printCompletion(shell string) error {
	switch shell {
	case "bash":
		fmt.Print(`_plsr_completions() {
    local cur prev commands
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    commands="create extract list info completion version help"

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        COMPREPLY=( $(compgen -W "${commands}" -- "${cur}") )
        return 0
    fi

    case "${COMP_WORDS[1]}" in
        create)
            COMPREPLY=( $(compgen -W "-o -v --workers --chunk-size --codec --preset -q --quiet -h --help" -- "${cur}") )
            ;;
        extract)
            COMPREPLY=( $(compgen -W "-o --workers -q --quiet -h --help" -- "${cur}") )
            ;;
        completion)
            COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") )
            ;;
    esac
}
complete -F _plsr_completions plsr
`)
	case "zsh":
		fmt.Print(`#compdef plsr

_plsr() {
  local -a commands
  commands=(
    'create:Create a new .plsr archive'
    'extract:Extract all or selected files from an archive'
    'list:List archive contents as a tree'
    'info:Display archive metadata'
    'completion:Generate shell completion scripts'
    'version:Print version information'
    'help:Show help'
  )
  _arguments '1: :->cmd' '*::arg:->args'
  case $state in
    cmd)
      _describe 'command' commands
      ;;
    args)
      _files
      ;;
  esac
}

_plsr "$@"
`)
	case "fish":
		fmt.Print(`complete -c plsr -f
complete -c plsr -n "__fish_use_subcommand" -a "create" -d "Create a new .plsr archive"
complete -c plsr -n "__fish_use_subcommand" -a "extract" -d "Extract all or selected files"
complete -c plsr -n "__fish_use_subcommand" -a "list" -d "List archive contents"
complete -c plsr -n "__fish_use_subcommand" -a "info" -d "Display archive metadata"
complete -c plsr -n "__fish_use_subcommand" -a "completion" -d "Generate shell completions"
complete -c plsr -n "__fish_use_subcommand" -a "version" -d "Print version information"
`)
	default:
		return fmt.Errorf("unsupported shell %q (expected bash, zsh, or fish)", shell)
	}
	return nil
}
