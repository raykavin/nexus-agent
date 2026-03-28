package knowledge

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	rmodels "github.com/raykavin/gorag/pkg/models"
)

const (
	defTextChunkSize    = 1200
	defCSVRowsPerChunk  = 20
	defParagraphOverlap = 1
	defSentenceOverlap  = 1
	defKnowledgeRole    = "user"
	knowledgeRoleSystem = "system"
)

var (
	ErrReadingKnowledgeFile = errors.New("error reading knowledge file")
	ErrParsingKnowledgeFile = errors.New("error parsing knowledge file")
)

var headingPattern = regexp.MustCompile(`^#{1,6}\s+`)

// fileEntry holds the resolved absolute path and the source label for a file.
type fileEntry struct {
	absPath string
	source  string
}

// ReadKnowledge reads and parses a knowledge base JSON file, returning expanded chunks.
func ReadKnowledge(path string) ([]rmodels.KnowledgeChunk, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrReadingKnowledgeFile, err)
	}

	var chunks []rmodels.KnowledgeChunk
	if err := json.Unmarshal(content, &chunks); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrParsingKnowledgeFile, err)
	}

	return expandKnowledgeChunks(chunks, filepath.Dir(path))
}

// CountIndexableChunks returns the number of non-empty chunks.
func CountIndexableChunks(chunks []rmodels.KnowledgeChunk) int {
	count := 0
	for _, c := range chunks {
		if strings.TrimSpace(c.Content) != "" {
			count++
		}
	}
	return count
}

func expandKnowledgeChunks(chunks []rmodels.KnowledgeChunk, baseDir string) ([]rmodels.KnowledgeChunk, error) {
	expanded := make([]rmodels.KnowledgeChunk, 0, len(chunks))

	for i, chunk := range chunks {
		baseID := strings.TrimSpace(chunk.ID)
		if baseID == "" {
			baseID = fmt.Sprintf("KB_%03d", i+1)
		}

		category := strings.TrimSpace(chunk.Category)
		role := normalizeKnowledgeRole(chunk.Role)

		if content := strings.TrimSpace(chunk.Content); content != "" {
			expanded = append(expanded, rmodels.KnowledgeChunk{
				ID:       baseID,
				Category: category,
				Role:     role,
				Content:  content,
				Source:   strings.TrimSpace(chunk.Source),
			})
		}

		filePaths, err := resolveChunkFiles(baseDir, chunk)
		if err != nil {
			return nil, fmt.Errorf("item %q: %w", baseID, err)
		}

		for fileIdx, entry := range filePaths {
			fChunks, err := loadFileChunks(entry.absPath)
			if err != nil {
				return nil, fmt.Errorf("error processing file %q in item %q: %w", entry.source, baseID, err)
			}

			fileIDPart := sanitizeIDPart(entry.source)
			for chunkIdx, text := range fChunks {
				if text = strings.TrimSpace(text); text == "" {
					continue
				}
				expanded = append(expanded, rmodels.KnowledgeChunk{
					ID:       buildChunkID(baseID, fileIDPart, fileIdx, chunkIdx, len(fChunks)),
					Category: category,
					Role:     role,
					Content:  text,
					Source:   entry.source,
				})
			}
		}
	}

	return expanded, nil
}

// resolveChunkFiles returns the ordered list of file entries for a chunk,
// combining explicit Files references and FilesPath glob/directory entries.
func resolveChunkFiles(baseDir string, chunk rmodels.KnowledgeChunk) ([]fileEntry, error) {
	var entries []fileEntry

	for _, fRef := range chunk.Files {
		if fRef = strings.TrimSpace(fRef); fRef == "" {
			continue
		}
		entries = append(entries, fileEntry{
			absPath: resolveKnowledgePath(baseDir, fRef),
			source:  filepath.ToSlash(fRef),
		})
	}

	if filesPath := strings.TrimSpace(chunk.FilesPath); filesPath != "" {
		collected, err := collectSupportedFiles(baseDir, filesPath)
		if err != nil {
			return nil, fmt.Errorf("error processing files_path %q: %w", filesPath, err)
		}
		for _, absPath := range collected {
			entries = append(entries, fileEntry{
				absPath: absPath,
				source:  relativePathOrOriginal(baseDir, absPath),
			})
		}
	}

	return entries, nil
}

func resolveKnowledgePath(baseDir, fileRef string) string {
	fileRef = filepath.Clean(strings.TrimSpace(fileRef))
	if filepath.IsAbs(fileRef) {
		return fileRef
	}
	if p := filepath.Join(baseDir, fileRef); fileExists(p) {
		return p
	}
	if wd, err := os.Getwd(); err == nil {
		if p := filepath.Join(wd, fileRef); fileExists(p) {
			return p
		}
	}
	return filepath.Join(baseDir, fileRef)
}

func collectSupportedFiles(baseDir, pathRef string) ([]string, error) {
	root := resolveKnowledgePath(baseDir, pathRef)

	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		if !isSupportedExtension(root) {
			return nil, fmt.Errorf("unsupported file extension: %q", pathRef)
		}
		return []string{root}, nil
	}

	var files []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && isSupportedExtension(path) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(files)

	if len(files) == 0 {
		return nil, fmt.Errorf("no supported files found in %q", pathRef)
	}

	return files, nil
}

func loadFileChunks(path string) ([]string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return loadCSVChunks(path)
	case ".txt", ".md", ".markdown":
		return loadTextChunks(path)
	default:
		return nil, fmt.Errorf("unsupported extension for indexing: %s", filepath.Ext(path))
	}
}

func loadTextChunks(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return splitTextIntoChunks(normalizeLineBreaks(string(data)), defTextChunkSize), nil
}

func loadCSVChunks(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return parseCSVChunks(bufio.NewReader(file))
}

// parseCSVChunks parses CSV content from an io.Reader and returns text chunks.
func parseCSVChunks(r io.Reader) ([]string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	headers := rows[0]
	useHeader := hasLikelyHeader(headers) && len(rows) > 1

	startRow := 0
	if useHeader {
		startRow = 1
	}

	lines := make([]string, 0, len(rows)-startRow)
	for rowIdx := startRow; rowIdx < len(rows); rowIdx++ {
		if line := stringifyCSVRow(rowIdx+1, rows[rowIdx], headers, useHeader); line != "" {
			lines = append(lines, line)
		}
	}

	return groupLinesIntoChunks(lines, defCSVRowsPerChunk), nil
}

// SplitFileContent chunks file content held in memory using the same logic as
// the static knowledge loader. filename is used only to determine the format
// by its extension (.md, .txt, .markdown, .csv).
func SplitFileContent(filename string, content []byte) ([]string, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".csv":
		return parseCSVChunks(bytes.NewReader(content))
	case ".txt", ".md", ".markdown":
		return splitTextIntoChunks(normalizeLineBreaks(string(content)), defTextChunkSize), nil
	default:
		return nil, fmt.Errorf("unsupported file extension %q: accepted extensions are .md, .txt, .csv", filepath.Ext(filename))
	}
}

func hasLikelyHeader(header []string) bool {
	nonEmpty := 0
	for _, v := range header {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "0123456789") {
			return false
		}
		nonEmpty++
	}
	return nonEmpty > 0
}

func stringifyCSVRow(rowNumber int, row, headers []string, useHeader bool) string {
	parts := make([]string, 0, len(row))
	for colIdx, raw := range row {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if useHeader && colIdx < len(headers) {
			if h := strings.TrimSpace(headers[colIdx]); h != "" {
				parts = append(parts, h+": "+value)
				continue
			}
		}
		parts = append(parts, "column "+strconv.Itoa(colIdx+1)+": "+value)
	}
	if len(parts) == 0 {
		return ""
	}
	return "row " + strconv.Itoa(rowNumber) + ": " + strings.Join(parts, "; ")
}

func groupLinesIntoChunks(lines []string, chunkLines int) []string {
	if chunkLines <= 0 {
		chunkLines = defCSVRowsPerChunk
	}
	chunks := make([]string, 0, (len(lines)+chunkLines-1)/chunkLines)
	for start := 0; start < len(lines); start += chunkLines {
		end := start + chunkLines
		if end > len(lines) {
			end = len(lines)
		}
		if chunk := strings.TrimSpace(strings.Join(lines[start:end], "\n")); chunk != "" {
			chunks = append(chunks, chunk)
		}
	}
	return chunks
}

func splitTextIntoChunks(text string, maxRunes int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if maxRunes <= 0 {
		maxRunes = defTextChunkSize
	}

	sections := splitMarkdownSections(text)
	chunks := make([]string, 0, len(sections))
	for _, section := range sections {
		paragraphs := splitParagraphs(section)
		expanded := make([]string, 0, len(paragraphs))
		for _, paragraph := range paragraphs {
			if runeCount(paragraph) > maxRunes {
				expanded = append(expanded, splitLongParagraph(paragraph, maxRunes)...)
				continue
			}
			expanded = append(expanded, paragraph)
		}
		chunks = append(chunks, chunkParagraphs(expanded, maxRunes, defParagraphOverlap)...)
	}
	return chunks
}

func splitMarkdownSections(text string) []string {
	lines := strings.Split(text, "\n")
	sections := make([]string, 0, 8)
	buffer := make([]string, 0, 32)

	for _, line := range lines {
		if headingPattern.MatchString(strings.TrimSpace(line)) && len(buffer) > 0 {
			if section := strings.TrimSpace(strings.Join(buffer, "\n")); section != "" {
				sections = append(sections, section)
			}
			buffer = buffer[:0]
		}
		buffer = append(buffer, line)
	}

	if len(buffer) > 0 {
		if section := strings.TrimSpace(strings.Join(buffer, "\n")); section != "" {
			sections = append(sections, section)
		}
	}

	if len(sections) == 0 {
		return []string{text}
	}
	return sections
}

func splitParagraphs(section string) []string {
	blocks := strings.Split(section, "\n\n")
	paragraphs := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if trimmed := strings.TrimSpace(block); trimmed != "" {
			paragraphs = append(paragraphs, trimmed)
		}
	}
	return paragraphs
}

func chunkParagraphs(paragraphs []string, maxRunes, overlap int) []string {
	if maxRunes <= 0 {
		maxRunes = defTextChunkSize
	}
	if overlap < 0 {
		overlap = 0
	}

	chunks := make([]string, 0, (len(paragraphs)+1)/2)
	for i := 0; i < len(paragraphs); {
		start := i
		var b strings.Builder
		count := 0

		for i < len(paragraphs) {
			paragraph := strings.TrimSpace(paragraphs[i])
			if paragraph == "" {
				i++
				continue
			}
			pRunes := runeCount(paragraph)
			if count > 0 && count+2+pRunes > maxRunes {
				break
			}
			if count == 0 && pRunes > maxRunes {
				break
			}
			if count > 0 {
				_, _ = b.WriteString("\n\n")
				count += 2
			}
			_, _ = b.WriteString(paragraph)
			count += pRunes
			i++
		}

		if b.Len() == 0 {
			for _, part := range hardSplit(paragraphs[i], maxRunes) {
				if part != "" {
					chunks = append(chunks, part)
				}
			}
			i++
			continue
		}

		if chunk := strings.TrimSpace(b.String()); chunk != "" {
			chunks = append(chunks, chunk)
		}

		if i >= len(paragraphs) {
			break
		}
		if overlap > 0 {
			next := i - overlap
			if next <= start {
				next = start + 1
			}
			i = next
		}
	}
	return chunks
}

func splitLongParagraph(paragraph string, maxRunes int) []string {
	sentences := splitIntoSentences(paragraph)
	if len(sentences) <= 1 {
		return hardSplit(paragraph, maxRunes)
	}
	return chunkParagraphs(sentences, maxRunes, defSentenceOverlap)
}

// SplitText chunks a plain text string using the default text chunk size.
// It is the exported entry point for dynamic ingestion of raw text.
func SplitText(text string) []string {
	return splitTextIntoChunks(normalizeLineBreaks(text), defTextChunkSize)
}

func splitIntoSentences(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}

	sentences := make([]string, 0, 8)
	start := 0
	for i, r := range runes {
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		if i+1 == len(runes) || unicode.IsSpace(runes[i+1]) {
			if sentence := strings.TrimSpace(string(runes[start : i+1])); sentence != "" {
				sentences = append(sentences, sentence)
			}
			start = i + 1
		}
	}

	if start < len(runes) {
		if sentence := strings.TrimSpace(string(runes[start:])); sentence != "" {
			sentences = append(sentences, sentence)
		}
	}

	return sentences
}

func hardSplit(text string, maxRunes int) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return []string{string(runes)}
	}

	chunks := make([]string, 0, (len(runes)+maxRunes-1)/maxRunes)
	for start := 0; start < len(runes); {
		end := start + maxRunes
		if end > len(runes) {
			end = len(runes)
		}
		if end < len(runes) {
			split := end
			for split > start && !unicode.IsSpace(runes[split-1]) {
				split--
			}
			if split > start {
				end = split
			}
		}
		if chunk := strings.TrimSpace(string(runes[start:end])); chunk != "" {
			chunks = append(chunks, chunk)
		}
		start = end
	}
	return chunks
}

func buildChunkID(baseID, fileIDPart string, fileIdx, chunkIdx, totalChunks int) string {
	if fileIDPart == "" {
		fileIDPart = "file"
	}
	id := fmt.Sprintf("%s_f%03d_%s", baseID, fileIdx+1, fileIDPart)
	if totalChunks > 1 {
		id += fmt.Sprintf("_%03d", chunkIdx+1)
	}
	return id
}

func sanitizeIDPart(filePath string) string {
	name := strings.ToLower(filepath.ToSlash(strings.TrimSpace(filePath)))
	name = strings.TrimSuffix(name, filepath.Ext(name))

	var b strings.Builder
	lastUnderscore := false
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			_, _ = b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			_ = b.WriteByte('_')
			lastUnderscore = true
		}
	}

	if out := strings.Trim(b.String(), "_"); out != "" {
		return out
	}
	return "file"
}

func relativePathOrOriginal(baseDir, targetPath string) string {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return filepath.ToSlash(targetPath)
	}
	return filepath.ToSlash(rel)
}

func isSupportedExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv", ".txt", ".md", ".markdown":
		return true
	default:
		return false
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// runeCount returns the number of Unicode code points in s.
func runeCount(s string) int {
	return utf8.RuneCountInString(s)
}

func normalizeLineBreaks(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func normalizeKnowledgeRole(role string) string {
	if strings.EqualFold(strings.TrimSpace(role), knowledgeRoleSystem) {
		return knowledgeRoleSystem
	}
	return defKnowledgeRole
}
