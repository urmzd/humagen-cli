package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// serverConfigFile is the local server's configuration, which humagenctl
// start reads from the settings folder.
const serverConfigFile = "humagen.yaml"

// newSystem is the document that says how the server runs, with nothing
// chosen. A file may leave it out, as one that only declares workspaces does.
const newSystem = "api_version: humagen/v1\nkind: System\nmetadata:\n  name: humagen\nspec: {}\n"

// saveHostTools chooses where the local server runs agents' tools from its
// next start: as processes of this machine, or in the server's own default,
// Docker. It changes that one choice and leaves the rest of the file. A
// sandbox a person set up in more detail is theirs to change.
func saveHostTools(dir string, host bool) error {
	if dir == "" {
		return errors.New("there is no home directory to keep the server's configuration in")
	}
	path := filepath.Join(dir, serverConfigFile)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if !host {
			return nil
		}
	} else if err != nil {
		return err
	}
	var docs []*yaml.Node
	var spec *yaml.Node
	system := false
	for dec := yaml.NewDecoder(bytes.NewReader(data)); ; {
		var doc yaml.Node
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		docs = append(docs, &doc)
		if len(doc.Content) == 1 {
			if kind := yamlValue(doc.Content[0], "kind"); kind != nil && kind.Value == "System" {
				system, spec = true, yamlValue(doc.Content[0], "spec")
			}
		}
	}
	if !system {
		if !host {
			return nil
		}
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(newSystem), &doc); err != nil {
			return err
		}
		docs, spec = append(docs, &doc), yamlValue(doc.Content[0], "spec")
	}
	if spec == nil || spec.Kind != yaml.MappingNode {
		return fmt.Errorf("%s has a System with no spec to change", path)
	}
	box := yamlValue(spec, "sandbox")
	if box != nil && (box.Kind != yaml.MappingNode || len(box.Content) != 2 || box.Content[0].Value != "kind") {
		return fmt.Errorf("%s sets up its own sandbox; change it there", path)
	}
	switch {
	case host && box != nil:
		box.Content[1].SetString("local")
	case host:
		spec.Style = 0
		value := &yaml.Node{}
		if err := value.Encode(map[string]string{"kind": "local"}); err != nil {
			return err
		}
		key := &yaml.Node{}
		key.SetString("sandbox")
		spec.Content = append(spec.Content, key, value)
	case box != nil:
		for i := 0; i < len(spec.Content); i += 2 {
			if spec.Content[i].Value == "sandbox" {
				spec.Content = append(spec.Content[:i], spec.Content[i+2:]...)
				break
			}
		}
	default:
		return nil
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	for _, d := range docs {
		if err := enc.Encode(d); err != nil {
			return err
		}
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return replaceKeepingMode(path, out.Bytes())
}

// yamlValue is the value of key in a mapping, or nil.
func yamlValue(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// replaceKeepingMode writes data to path in one step, keeping the mode of a
// file already there. A new one is the person's alone.
func replaceKeepingMode(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return replaceFile(path, data, mode)
}
