package sourceindex

import (
	"path"
	"regexp"
	"strings"
)

const (
	markdownChunkLines = 50
	codeChunkLines     = 40
	codeChunkStep      = 30
)

var markdownHeadingPattern = regexp.MustCompile(`^#{1,6}\s`)

type textChunk struct {
	StartLine int
	EndLine   int
	Text      string
}

func chunksForFile(relativePath string, content []byte) []textChunk {
	lines := splitContentLines(string(content))
	if len(lines) == 0 {
		return nil
	}
	switch strings.ToLower(path.Ext(relativePath)) {
	case ".md", ".markdown":
		return markdownChunks(lines)
	case ".go", ".cs":
		return codeChunks(lines)
	default:
		return nil
	}
}

func splitContentLines(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	return lines
}

func markdownChunks(lines []string) []textChunk {
	type section struct {
		start int
		end   int
	}
	sections := make([]section, 0, 4)
	sectionStart := 1
	for index, line := range lines {
		if index == 0 {
			continue
		}
		if markdownHeadingPattern.MatchString(line) {
			sections = append(sections, section{start: sectionStart, end: index})
			sectionStart = index + 1
		}
	}
	sections = append(sections, section{start: sectionStart, end: len(lines)})

	var chunks []textChunk
	for _, section := range sections {
		for start := section.start; start <= section.end; start += markdownChunkLines {
			end := start + markdownChunkLines - 1
			if end > section.end {
				end = section.end
			}
			text := strings.Join(lines[start-1:end], "\n")
			if strings.TrimSpace(text) == "" {
				continue
			}
			chunks = append(chunks, textChunk{StartLine: start, EndLine: end, Text: text})
		}
	}
	return chunks
}

func codeChunks(lines []string) []textChunk {
	var chunks []textChunk
	total := len(lines)
	for start := 1; start <= total; start += codeChunkStep {
		end := start + codeChunkLines - 1
		if end > total {
			end = total
		}
		text := strings.Join(lines[start-1:end], "\n")
		if strings.TrimSpace(text) != "" {
			chunks = append(chunks, textChunk{StartLine: start, EndLine: end, Text: text})
		}
		if end == total {
			break
		}
	}
	return chunks
}
