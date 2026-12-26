package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"zbot/engine/einohand/lib/noclobber"
)

const legacyAgentMaxBytes = 512 << 10

// migrateAgentFilesToYAML converts any legacy Markdown (.md) or non-canonical
// YAML (.yml, uppercase .YAML/.YML) regular files in ~/.zbot/agents/ into
// canonical `<stem>.yaml` files and archives each converted original under
// `<data>/legacy-agents/` (outside agents/ so fsnotify never watches archives
// and user bytes are never deleted).
//
// Crash-restartable and case-insensitive-FS safe:
//   - If a prior run wrote `<stem>.yaml` and crashed before archiving the
//     source, a retry seeing byte-identical `<stem>.yaml` (distinct file)
//     finishes archiving.
//   - On case-insensitive filesystems where `foo.YAML` and `foo.yaml` refer to
//     the same inode (`os.SameFile`), the original bytes are archived first,
//     then replaced via a two-step lowercase rename without deleting the live
//     agent.
//   - True conflicts or unparseable/oversized/non-regular sources are left
//     untouched so loadAgents surfaces them as loud LoadErrors.
func migrateAgentFilesToYAML(ctx context.Context, paths Paths) error {
	if paths.AgentsDir == "" {
		return nil
	}
	entries, err := os.ReadDir(paths.AgentsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("config: scan legacy agents: %w", err)
	}
	archiveDir := filepath.Join(paths.DataDir, "legacy-agents")
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name := e.Name()
		ext := filepath.Ext(name)
		lowerExt := strings.ToLower(ext)
		if ext == ".yaml" {
			continue // already canonical
		}
		if lowerExt != ".md" && lowerExt != ".yml" && lowerExt != ".yaml" {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() || info.Size() > legacyAgentMaxBytes {
			// Non-regular (symlink) or oversized: leave untouched for loud LoadError.
			continue
		}
		srcPath := filepath.Join(paths.AgentsDir, name)
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("config: read legacy agent %s: %w", name, err)
		}
		var converted []byte
		if lowerExt == ".md" {
			converted, err = convertMarkdownAgentToYAML(raw)
		} else {
			converted, err = normalizeLegacyYAMLAgent(raw)
		}
		if err != nil || len(converted) > legacyAgentMaxBytes {
			continue
		}
		stem := strings.TrimSuffix(name, ext)
		targetName := stem + ".yaml"
		targetPath := filepath.Join(paths.AgentsDir, targetName)
		if err := commitLegacyAgentMigration(paths.AgentsDir, srcPath, targetPath, targetName, archiveDir, name, raw, converted); err != nil {
			return err
		}
	}
	return nil
}

func commitLegacyAgentMigration(agentsDir, srcPath, targetPath, targetName, archiveDir, origName string, origRaw, converted []byte) error {
	srcInfo, err := os.Lstat(srcPath)
	if err != nil {
		return fmt.Errorf("config: stat %s: %w", srcPath, err)
	}
	dstInfo, derr := os.Lstat(targetPath)
	if derr == nil && os.SameFile(srcInfo, dstInfo) {
		// Case-insensitive FS (e.g. foo.YAML == foo.yaml): archive a no-clobber
		// copy first, then rewrite to canonical lowercase filename via a staging
		// name so the live agent is never deleted.
		if err := archiveBytesCopy(archiveDir, origName, origRaw); err != nil {
			return fmt.Errorf("config: archive legacy agent %s: %w", origName, err)
		}
		stagePath := filepath.Join(agentsDir, fmt.Sprintf(".%s.%d.migrate", targetName, time.Now().UnixNano()))
		if err := noclobber.ReplaceFile(stagePath, converted); err != nil {
			return fmt.Errorf("config: stage %s: %w", origName, err)
		}
		if err := os.Remove(srcPath); err != nil {
			_ = os.Remove(stagePath)
			return fmt.Errorf("config: replace case-only %s: %w", origName, err)
		}
		if err := os.Rename(stagePath, targetPath); err != nil {
			return fmt.Errorf("config: finalize %s: %w", targetName, err)
		}
		return nil
	}
	if derr == nil {
		existing, rerr := os.ReadFile(targetPath)
		if rerr != nil {
			return fmt.Errorf("config: read existing %s: %w", targetPath, rerr)
		}
		if !bytes.Equal(existing, converted) {
			return nil // conflict with an independent .yaml file: leave both intact
		}
		// Identical bytes (crash after write, before archive): finish archiving.
	} else if !os.IsNotExist(derr) {
		return fmt.Errorf("config: stat %s: %w", targetPath, derr)
	} else {
		if _, ierr := noclobber.InstallFile(agentsDir, targetName, converted); ierr != nil {
			if noclobber.IsExist(ierr) {
				return nil
			}
			return fmt.Errorf("config: migrate %s: %w", origName, ierr)
		}
	}
	if err := archiveLegacyAgent(srcPath, archiveDir, origName); err != nil {
		return fmt.Errorf("config: archive legacy agent %s: %w", origName, err)
	}
	return nil
}

func archiveBytesCopy(archiveDir, baseName string, raw []byte) error {
	if _, err := noclobber.InstallFile(archiveDir, baseName, raw); err == nil {
		return nil
	} else if !noclobber.IsExist(err) {
		return err
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	alt := fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext)
	_, err := noclobber.InstallFile(archiveDir, alt, raw)
	return err
}

// archiveLegacyAgent moves srcPath into archiveDir without ever clobbering an
// existing archived file.
func archiveLegacyAgent(srcPath, archiveDir, baseName string) error {
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(archiveDir, baseName)
	err := noclobber.Move(srcPath, dst)
	if err == nil {
		return nil
	}
	if !noclobber.IsExist(err) {
		return err
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	alt := filepath.Join(archiveDir, fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext))
	return noclobber.Move(srcPath, alt)
}

func convertMarkdownAgentToYAML(raw []byte) ([]byte, error) {
	fm, body, ok := splitAgentFrontmatter(string(raw))
	if !ok {
		return nil, fmt.Errorf("no YAML frontmatter")
	}
	doc, err := decodeSingleYAMLMapping([]byte(fm))
	if err != nil {
		return nil, err
	}
	mapping := doc.Content[0]
	hasName := false
	hasSystemPrompt := false
	sysPromptValIdx := -1
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		switch mapping.Content[i].Value {
		case "name":
			if strings.TrimSpace(mapping.Content[i+1].Value) != "" {
				hasName = true
			}
		case "system_prompt":
			sysPromptValIdx = i + 1
			if strings.TrimSpace(mapping.Content[i+1].Value) != "" {
				hasSystemPrompt = true
			}
		}
	}
	if !hasName {
		return nil, fmt.Errorf("missing agent name")
	}
	body = strings.TrimSpace(body)
	if body != "" && !hasSystemPrompt {
		style := yaml.Style(0)
		val := body
		if strings.Contains(body, "\n") {
			style = yaml.LiteralStyle
			val = body + "\n"
		}
		valNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val, Style: style}
		if sysPromptValIdx >= 0 {
			mapping.Content[sysPromptValIdx] = valNode
		} else {
			mapping.Content = append(mapping.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "system_prompt"},
				valNode,
			)
		}
	}
	return encodeYAMLNode(doc)
}

func normalizeLegacyYAMLAgent(raw []byte) ([]byte, error) {
	doc, err := decodeSingleYAMLMapping(raw)
	if err != nil {
		return nil, err
	}
	mapping := doc.Content[0]
	hasName := false
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "name" && strings.TrimSpace(mapping.Content[i+1].Value) != "" {
			hasName = true
			break
		}
	}
	if !hasName {
		return nil, fmt.Errorf("missing agent name")
	}
	return encodeYAMLNode(doc)
}

func decodeSingleYAMLMapping(raw []byte) (*yaml.Node, error) {
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("multiple YAML documents")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("expected YAML mapping")
	}
	return &doc, nil
}

func encodeYAMLNode(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func splitAgentFrontmatter(raw string) (fm, body string, ok bool) {
	s := strings.TrimPrefix(strings.ReplaceAll(raw, "\r\n", "\n"), "\ufeff")
	if !strings.HasPrefix(s, "---\n") {
		return "", raw, false
	}
	rest := s[4:]
	if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
		return rest[:idx], rest[idx+5:], true
	}
	if strings.HasSuffix(rest, "\n---") {
		return rest[:len(rest)-4], "", true
	}
	return "", raw, false
}
