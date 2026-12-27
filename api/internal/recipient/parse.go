package recipient

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// FileProblem is a safe explanation of why a file was not imported.
type FileProblem struct {
	Code    string
	Message string
}

func (e *FileProblem) Error() string { return e.Message }

func problem(code, message string) error {
	return &FileProblem{Code: code, Message: message}
}

// Parse reads a CSV or XLSX employee file. It does not execute formulas, macros, or links.
func Parse(filename string, body []byte, limits Limits) ([]Raw, error) {
	limits = limits.normalized()
	if int64(len(body)) > limits.MaxUpload {
		return nil, problem("file_too_large", "The file is larger than the 2 MB import limit.")
	}
	kind, err := kindOf(filename, body)
	if err != nil {
		return nil, err
	}
	var rows []Raw
	switch kind {
	case "csv":
		rows, err = parseCSV(body)
	case "xlsx":
		rows, err = parseXLSX(body, limits)
	default:
		return nil, problem("file_type", "Use a CSV or Excel .xlsx file.")
	}
	if err != nil {
		return nil, err
	}
	data := 0
	for _, row := range rows {
		if !rowEmpty(row) {
			data++
		}
	}
	if data > limits.MaxRows {
		return nil, problem("row_limit", "The file has more than 5000 data rows. Split it into smaller files and import each one. This limit is per file, not a cap on the company directory.")
	}
	return rows, nil
}

func kindOf(filename string, body []byte) (string, error) {
	ext := strings.ToLower(path.Ext(cleanFilename(filename)))
	switch ext {
	case ".xls":
		return "", problem("file_type", "Legacy .xls workbooks are not supported. Save the file as .xlsx or CSV and upload it again.")
	case ".xlsx":
		if isOLE(body) {
			return "", problem("file_type", "Legacy .xls workbooks are not supported. Save the file as .xlsx or CSV and upload it again.")
		}
		return "xlsx", nil
	case ".csv", ".txt":
		return "csv", nil
	case "":
		if isOLE(body) {
			return "", problem("file_type", "Legacy .xls workbooks are not supported. Save the file as .xlsx or CSV and upload it again.")
		}
		if isZIP(body) {
			return "xlsx", nil
		}
		return "csv", nil
	default:
		return "", problem("file_type", "Use a CSV or Excel .xlsx file.")
	}
}

func parseCSV(body []byte) ([]Raw, error) {
	if !utf8.Valid(body) {
		return nil, problem("malformed", "The CSV file must be UTF-8 text.")
	}
	body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(body))
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false
	records, err := reader.ReadAll()
	if err != nil {
		return nil, problem("malformed", "The CSV file could not be read. Check quotes, commas, and line endings.")
	}
	if len(records) == 0 {
		return nil, problem("headers", "The header row is missing. Download the template and keep its column names.")
	}
	index, err := headerIndex(records[0])
	if err != nil {
		return nil, err
	}
	rows := make([]Raw, 0, len(records)-1)
	for i, record := range records[1:] {
		if len(record) > len(Headers) {
			return nil, problem("malformed", fmt.Sprintf("Row %d has more columns than the header.", i+2))
		}
		rows = append(rows, rawFrom(i+2, record, index))
	}
	return rows, nil
}

func parseXLSX(body []byte, limits Limits) ([]Raw, error) {
	if !isZIP(body) {
		return nil, problem("malformed", "The workbook could not be read. Upload a valid .xlsx file.")
	}
	if err := inspectZip(body, limits.MaxUnzip); err != nil {
		return nil, err
	}
	book, err := excelize.OpenReader(bytes.NewReader(body), excelize.Options{
		UnzipSizeLimit:    limits.MaxUnzip,
		UnzipXMLSizeLimit: limits.MaxUnzip,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "size") {
			return nil, problem("file_too_large", "The workbook expands beyond the 20 MB processing limit.")
		}
		return nil, problem("malformed", "The workbook could not be read. Upload a valid .xlsx file.")
	}
	defer func() { _ = book.Close() }()
	sheets := book.GetSheetList()
	if len(sheets) == 0 {
		return nil, problem("headers", "The header row is missing. Download the template and keep its column names.")
	}
	sheet := sheets[0]
	grid, err := book.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, problem("malformed", "The workbook could not be read. Upload a valid .xlsx file.")
	}
	if len(grid) == 0 {
		return nil, problem("headers", "The header row is missing. Download the template and keep its column names.")
	}
	for r := range grid {
		for c := range grid[r] {
			cell, cellErr := excelize.CoordinatesToCellName(c+1, r+1)
			if cellErr != nil {
				continue
			}
			formula, formulaErr := book.GetCellFormula(sheet, cell)
			if formulaErr == nil && strings.TrimSpace(formula) != "" {
				grid[r][c] = "=" + formula
			}
		}
	}
	index, err := headerIndex(grid[0])
	if err != nil {
		return nil, err
	}
	rows := make([]Raw, 0, len(grid)-1)
	for i, record := range grid[1:] {
		if len(record) > len(Headers) {
			return nil, problem("malformed", fmt.Sprintf("Row %d has more columns than the header.", i+2))
		}
		rows = append(rows, rawFrom(i+2, record, index))
	}
	return rows, nil
}

func inspectZip(body []byte, maxUnzip int64) error {
	reader, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return problem("malformed", "The workbook could not be read. Upload a valid .xlsx file.")
	}
	if len(reader.File) > 64 {
		return problem("file_too_large", "The workbook contains more internal files than the import allows.")
	}
	var uncompressed uint64
	for _, file := range reader.File {
		uncompressed += file.UncompressedSize64
		if uncompressed > uint64(maxUnzip) {
			return problem("file_too_large", "The workbook expands beyond the 20 MB processing limit.")
		}
		name := strings.ToLower(file.Name)
		if strings.Contains(name, "vbaproject") || strings.Contains(name, "externallink") || strings.Contains(name, "embeddings") || strings.Contains(name, "macrosheets") {
			return problem("unsafe_workbook", "The workbook contains macros, external links, or embedded content. Upload a plain worksheet without them.")
		}
	}
	return nil
}

func headerIndex(header []string) (map[string]int, error) {
	if len(header) == 0 {
		return nil, problem("headers", "The header row is missing. Download the template and keep its column names.")
	}
	index := map[string]int{}
	for i, cell := range header {
		name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(cell, "\uFEFF")))
		if name == "" {
			continue
		}
		if _, ok := index[name]; ok {
			return nil, problem("headers", "A required column is duplicated: "+name+".")
		}
		index[name] = i
	}
	var missing []string
	for _, name := range Headers {
		if _, ok := index[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, problem("headers", "The header row is missing: "+strings.Join(missing, ", ")+". Download the template and keep its column names.")
	}
	for name := range index {
		known := false
		for _, header := range Headers {
			if header == name {
				known = true
			}
		}
		if !known {
			return nil, problem("headers", "The column "+name+" is not in the template. Remove it or download a new template.")
		}
	}
	return index, nil
}

func rawFrom(source int, record []string, index map[string]int) Raw {
	cell := func(name string) string {
		pos, ok := index[name]
		if !ok || pos >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[pos])
	}
	return Raw{
		SourceRow:    source,
		EmployeeID:   cell("employee_id"),
		Name:         cell("name"),
		Email:        cell("email"),
		Phone:        cell("phone"),
		BudgetGroup:  cell("budget_group"),
		Department:   cell("department"),
		Active:       cell("active"),
		Band:         normalizeNumber(cell("band")),
		AddressLine1: cell("address_line_1"),
		AddressLine2: cell("address_line_2"),
		City:         cell("city"),
		State:        cell("state"),
		PIN:          normalizeNumber(cell("pin")),
	}
}

func normalizeNumber(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasSuffix(value, ".0") {
		return strings.TrimSuffix(value, ".0")
	}
	return value
}

func cleanFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		return "upload.csv"
	}
	if len(name) > 180 {
		return name[:180]
	}
	return name
}

func isZIP(body []byte) bool {
	return len(body) >= 4 && body[0] == 'P' && body[1] == 'K'
}

func isOLE(body []byte) bool {
	return len(body) >= 8 && bytes.Equal(body[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
}

// TemplateCSV returns the header and one example row.
func TemplateCSV() ([]byte, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write(Headers); err != nil {
		return nil, err
	}
	if err := writer.Write(exampleCells()); err != nil {
		return nil, err
	}
	writer.Flush()
	return buf.Bytes(), writer.Error()
}

// TemplateXLSX returns the header and one example row. The band example is numeric.
func TemplateXLSX() ([]byte, error) {
	book := excelize.NewFile()
	defer func() { _ = book.Close() }()
	sheet := book.GetSheetName(0)
	for i, header := range Headers {
		cell, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			return nil, err
		}
		if err := book.SetCellStr(sheet, cell, header); err != nil {
			return nil, err
		}
	}
	for i, value := range exampleCells() {
		cell, err := excelize.CoordinatesToCellName(i+1, 2)
		if err != nil {
			return nil, err
		}
		if Headers[i] == "band" {
			if err := book.SetCellInt(sheet, cell, 1500); err != nil {
				return nil, err
			}
			continue
		}
		if err := book.SetCellStr(sheet, cell, value); err != nil {
			return nil, err
		}
	}
	buf, err := book.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func exampleCells() []string {
	return []string{"EXAMPLE", "EXAMPLE ONLY", "example@example.com", "9000000000", "Team", "", "yes", "1500", "", "", "", "", ""}
}

// ErrorReportCSV renders row issues. Values that look like formulas are quoted.
func ErrorReportCSV(rows []PreviewRow) ([]byte, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write([]string{"source_row", "field", "value", "message", "suggestion"}); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if len(row.Issues) == 0 {
			continue
		}
		for _, issue := range row.Issues {
			record := []string{fmt.Sprintf("%d", row.SourceRow), safeCell(issue.Field), safeCell(issue.Value), safeCell(issue.Message), safeCell(issue.Suggestion)}
			if err := writer.Write(record); err != nil {
				return nil, err
			}
		}
	}
	writer.Flush()
	return buf.Bytes(), writer.Error()
}

// EmployeeCSV exports name, email and phone only.
func EmployeeCSV(rows []Recipient) ([]byte, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write([]string{"name", "email", "phone"}); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err := writer.Write([]string{safeCell(row.Name), safeCell(row.Email), safeCell(row.Phone)}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buf.Bytes(), writer.Error()
}

func safeCell(value string) string {
	if value == "" {
		return ""
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

// ReadLimited reads a multipart part up to the upload limit.
func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, problem("file_too_large", "The file is larger than the 2 MB import limit.")
	}
	return body, nil
}

func counts(rows []PreviewRow) (total, valid, invalid, duplicate, ignored int) {
	total = len(rows)
	for _, row := range rows {
		switch row.Status {
		case statusValid:
			valid++
		case statusInvalid:
			invalid++
		case statusDuplicate:
			duplicate++
		case statusIgnored:
			ignored++
		default:
			invalid++
		}
	}
	return total, valid, invalid, duplicate, ignored
}

// AsFileProblem reports whether err explains a rejected file.
func AsFileProblem(err error) (*FileProblem, bool) {
	var problem *FileProblem
	if errors.As(err, &problem) {
		return problem, true
	}
	return nil, false
}
