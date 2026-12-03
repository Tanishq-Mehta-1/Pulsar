package main

import (
	"fmt"
	"os"
	"path/filepath"
	archive "pulsar/internal"
	"slices"
	"strings"
)

type TreeNode struct {
	Name     string
	IsDir    bool
	Children map[string]*TreeNode
}

func buildTreeV2(entries []archive.FileEntryChunk) *TreeNode {
	root := &TreeNode{
		Name:     "",
		IsDir:    true,
		Children: make(map[string]*TreeNode),
	}

	for _, entry := range entries {
		parts := strings.Split(filepath.ToSlash(entry.Filename), "/")

		current := root
		for i, part := range parts {
			if part == "" {
				continue
			}

			child, exists := current.Children[part]

			if !exists {
				child = &TreeNode{
					Name:     part,
					IsDir:    i < len(parts)-1 || entry.Type == archive.Directory,
					Children: make(map[string]*TreeNode),
				}

				current.Children[part] = child
			}

			current = child
		}
	}

	return root
}

func buildTreeV1(entries []archive.FileEntry) *TreeNode {
	root := &TreeNode{
		Name:     "",
		IsDir:    true,
		Children: make(map[string]*TreeNode),
	}

	for _, entry := range entries {
		parts := strings.Split(filepath.ToSlash(entry.Filename), "/")

		current := root
		for i, part := range parts {
			if part == "" {
				continue
			}

			child, exists := current.Children[part]

			if !exists {
				child = &TreeNode{
					Name:     part,
					IsDir:    i < len(parts)-1 || entry.Type == archive.Directory,
					Children: make(map[string]*TreeNode),
				}

				current.Children[part] = child
			}

			current = child
		}
	}

	return root
}

func printTree(node *TreeNode, prefix string) {

	keys := make([]string, 0, len(node.Children))

	for key := range node.Children {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for i, key := range keys {
		child := node.Children[key]

		isLast := i == len(keys)-1

		connector := "├── "
		nextPrefix := prefix + "│   "

		if isLast {
			connector = "└── "
			nextPrefix = prefix + "    "
		}

		name := child.Name
		if child.IsDir {
			name = styleBlue(os.Stdout, name+"/")
		}

		fmt.Println(prefix + connector + name)

		if child.IsDir {
			printTree(child, nextPrefix)
		}
	}
}

func list(path string) error {

	reader := archive.ArchiveReader{}
	if err := reader.OpenArchive(path); err != nil {
		return err
	}

	defer reader.Close()

	// fmt.Println("Archive contents:")

	//build the tree
	var tree *TreeNode

	if reader.Version == 1 {
		tree = buildTreeV1(reader.Files)
	} else if reader.Version == 2 {
		tree = buildTreeV2(reader.FilesV2)
	}
	printTree(tree, "")

	return nil
}
