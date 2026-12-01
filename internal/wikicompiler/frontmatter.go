package wikicompiler

import "strings"

type Frontmatter struct {
	Type           string          `json:"type,omitempty"`
	Title          string          `json:"title,omitempty"`
	Description    string          `json:"description,omitempty"`
	Resource       string          `json:"resource,omitempty"`
	Tags           []string        `json:"tags,omitempty"`
	DependsOn      []string        `json:"dependsOn,omitempty"`
	SeeAlso        []string        `json:"seeAlso,omitempty"`
	Status         string          `json:"status,omitempty"`
	Owner          string          `json:"owner,omitempty"`
	Timestamp      string          `json:"timestamp,omitempty"`
	ManagedBy      string          `json:"managedBy,omitempty"`
	SourcePaths    []string        `json:"sourcePaths,omitempty"`
	Symbols        []string        `json:"symbols,omitempty"`
	SourceRevision string          `json:"sourceRevision,omitempty"`
	GeneratedBy    string          `json:"generatedBy,omitempty"`
	Routing        RoutingMetadata `json:"routing,omitempty"`
	Raw            string          `json:"raw,omitempty"`
}

type RoutingMetadata struct {
	Aliases  RoutingAliases  `json:"aliases,omitempty"`
	Keywords RoutingKeywords `json:"keywords,omitempty"`
}

type RoutingAliases struct {
	Values []string           `json:"values,omitempty"`
	ZH     []string           `json:"zh,omitempty"`
	EN     []string           `json:"en,omitempty"`
	Pairs  []RoutingAliasPair `json:"pairs,omitempty"`
}

type RoutingAliasPair struct {
	ZH string `json:"zh,omitempty"`
	EN string `json:"en,omitempty"`
}

type RoutingKeywords struct {
	Values []string `json:"values,omitempty"`
	ZH     []string `json:"zh,omitempty"`
	EN     []string `json:"en,omitempty"`
}

func ParseFrontmatter(content string) (Frontmatter, string, bool) {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.TrimLeft(text, " \t\n")
	if !strings.HasPrefix(text, "---\n") {
		return Frontmatter{}, text, false
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return Frontmatter{}, text, false
	}
	raw := text[4 : 4+end]
	after := text[4+end+len("\n---"):]
	after = strings.TrimLeft(after, "\n")
	fm := Frontmatter{Raw: raw}
	// blockList collects "- item" lines under a top-level list key written in
	// block style (the form OpenWiki 0.3 emits for tags and sourcePaths).
	var blockList *[]string
	setList := func(target *[]string, value string, indent int) {
		blockList = nil
		if value == "" {
			if indent == 0 {
				*target = nil
				blockList = target
			}
			return
		}
		// A nested key (for example openwiki.source_paths) must not replace the
		// top-level list that is already set.
		if indent == 0 || len(*target) == 0 {
			*target = parseInlineList(value)
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		if blockList != nil {
			trimmedLine := strings.TrimSpace(line)
			if trimmedLine == "" {
				continue
			}
			if strings.HasPrefix(trimmedLine, "- ") {
				if item := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmedLine, "- ")), "\"'"); item != "" {
					*blockList = append(*blockList, item)
				}
				continue
			}
			blockList = nil
		}
		indent := leadingSpaces(line)
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), "\"")
		switch key {
		case "type":
			fm.Type = value
		case "title":
			fm.Title = value
		case "description":
			fm.Description = value
		case "resource":
			fm.Resource = value
		case "tags":
			setList(&fm.Tags, value, indent)
		case "depends_on", "dependsOn":
			setList(&fm.DependsOn, value, indent)
		case "see_also", "seeAlso":
			setList(&fm.SeeAlso, value, indent)
		case "status":
			fm.Status = value
		case "owner":
			fm.Owner = value
		case "timestamp":
			fm.Timestamp = value
		case "managed_by", "managedBy":
			fm.ManagedBy = value
		case "symbols":
			setList(&fm.Symbols, value, indent)
		case "source_paths", "sourcePaths":
			setList(&fm.SourcePaths, value, indent)
		case "source_revision", "sourceRevision":
			fm.SourceRevision = value
		case "generated_by", "generatedBy":
			fm.GeneratedBy = value
		}
	}
	fm.Routing = parseRoutingMetadata(raw)
	return fm, after, true
}

func parseRoutingMetadata(raw string) RoutingMetadata {
	var routing RoutingMetadata
	lines := strings.Split(raw, "\n")
	inRouting := false
	section := ""
	inPairs := false
	pairIndex := -1
	// listTarget collects block-list items ("- value") under an empty "zh:" or
	// "en:" key, the form OpenWiki writes for aliases and keywords.
	var listTarget *[]string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := leadingSpaces(line)
		trimmed := strings.TrimSpace(line)
		if indent == 0 {
			inRouting = strings.TrimSuffix(trimmed, ":") == "routing"
			section = ""
			inPairs = false
			pairIndex = -1
			listTarget = nil
			continue
		}
		if !inRouting {
			continue
		}
		if indent == 2 {
			key, value, ok := strings.Cut(trimmed, ":")
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			section = key
			inPairs = false
			pairIndex = -1
			listTarget = nil
			if ok && value != "" {
				switch key {
				case "aliases":
					routing.Aliases.Values = parseInlineList(value)
				case "keywords":
					routing.Keywords.Values = parseInlineList(value)
				}
			}
			continue
		}
		if indent == 4 {
			key, value, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			listTarget = nil
			switch section {
			case "aliases":
				switch key {
				case "zh":
					routing.Aliases.ZH = parseInlineList(value)
					listTarget = &routing.Aliases.ZH
				case "en":
					routing.Aliases.EN = parseInlineList(value)
					listTarget = &routing.Aliases.EN
				case "pairs":
					inPairs = true
				}
			case "keywords":
				switch key {
				case "zh":
					routing.Keywords.ZH = parseInlineList(value)
					listTarget = &routing.Keywords.ZH
				case "en":
					routing.Keywords.EN = parseInlineList(value)
					listTarget = &routing.Keywords.EN
				}
			}
			if value != "" {
				listTarget = nil
			}
			continue
		}
		if listTarget != nil && indent >= 6 && strings.HasPrefix(trimmed, "- ") {
			if item := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")), "\""); item != "" {
				*listTarget = append(*listTarget, item)
			}
			continue
		}
		if section == "aliases" && inPairs && indent >= 6 {
			trimmed = strings.TrimPrefix(trimmed, "- ")
			key, value, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.Trim(strings.TrimSpace(value), "\"")
			if strings.HasPrefix(strings.TrimSpace(line), "- ") {
				routing.Aliases.Pairs = append(routing.Aliases.Pairs, RoutingAliasPair{})
				pairIndex = len(routing.Aliases.Pairs) - 1
			}
			if pairIndex < 0 {
				continue
			}
			switch key {
			case "zh":
				routing.Aliases.Pairs[pairIndex].ZH = value
			case "en":
				routing.Aliases.Pairs[pairIndex].EN = value
			}
		}
	}
	return routing
}

func leadingSpaces(line string) int {
	count := 0
	for _, r := range line {
		if r != ' ' {
			break
		}
		count++
	}
	return count
}

func parseInlineList(value string) []string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.Trim(strings.TrimSpace(part), "\"")
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}
