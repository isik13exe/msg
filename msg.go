package msg

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// IsTerm is what decides if the ansi characters gets written to not
var IsTerm bool = true

// Spliter is a helpful struct for saving output to a file or secondary Writer
type Spliter struct {
	Value string
	Wr    io.Writer
	Extra io.Writer
}

// Color is a helpful struct for managing colors for ansi output
type Color struct {
	R uint8
	G uint8
	B uint8
}

// String create ansi character from the Color c
func (c Color) String() string {
	return Rgb(c.R, c.G, c.B)
}

// Color constants for common colors
var (
	Red     = Color{255, 10, 10}
	Blue    = Color{10, 10, 255}
	Green   = Color{10, 255, 10}
	Yellow  = Color{255, 255, 10}
	Orange  = Color{255, 165, 0}
	Magenta = Color{255, 10, 255}
	White   = Color{255, 255, 255}
	Black   = Color{0, 0, 0}
	Grey    = Color{128, 128, 128}
)

// Write makes the Splitter write into its main output and secondary output
func (e *Spliter) Write(p []byte) (n int, err error) {
	e.Value = string(p)
	e.Wr.Write(p)
	if e.Extra != nil {
		e.Extra.Write(p)
	}
	return len(p), nil
}

// ErrorSplitter provides a tool to split the stream to a file and stderr
func ErrorSplitter(filename string) *Spliter {
	if filename != "" {
		f, _ := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY, 0644)
		return &Spliter{
			Wr:    os.Stderr,
			Extra: f,
		}
	}
	return &Spliter{
		Wr: os.Stderr,
	}
}

// FileSplitter provides a tool to split the stream to a file and stdout
func FileSplitter(filename string) *Spliter {
	if filename != "" {
		f, _ := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY, 0644)
		return &Spliter{
			Wr:    os.Stdout,
			Extra: f,
		}
	}
	return &Spliter{
		Wr: os.Stdout,
	}
}

// Check checks if the output is a terminal or pipe/file. It should be used before using color-based functions
func Check() bool {
	IsTerm = IsTerminal(os.Stdout.Fd())
	return IsTerm
}

// Rgb create ansi character for the specified r(ed) g(reen) b(lue) values
func Rgb(r, g, b uint8) string {
	return Sprintf("\x1b[38;2;%;%;%m", r, g, b)
}

// Reset create ansi character used to reset color of output
func Reset() string {
	return "\x1b[0m"
}

// Reds appends Red ansi chacter and reset to the strign s
func Reds(s string) string {
	return Red.String() + s + Reset()
}

// Blues appends Blue ansi chacter and reset to the strign s
func Blues(s string) string {
	return Blue.String() + s + Reset()
}

// Greens appends Green ansi chacter and reset to the strign s
func Greens(s string) string {
	return Green.String() + s + Reset()
}

func Yellows(s string) string {
	return Yellow.String() + s + Reset()
}

func Oranges(s string) string {
	return Orange.String() + s + Reset()
}

type Printer struct {
	Fprintf  func(io.Writer, string, ...any) (int, error)
	Fprintln func(io.Writer, ...any) (int, error)
	Fprint   func(io.Writer, ...any) (int, error)
	Sprintf  func(string, ...any) string
	Sprint   func(...any) string
	Sprintln func(...any) string
}

type Entry struct {
	Level       Level     
	Message     string
	Time        time.Time 
	Time_format string    
}

func (e *Entry) String() string {
	return Sprintf("[%] (%) \"%\"", e.Level.String(), e.Time, e.Message)
}

func (e *Entry) UnmarshalJSON(data []byte) error {
	type alias struct {
		Level      string `json:"level"`
		Message    string `json:"message"`
		Time       string `json:"time"`
		TimeFormat string `json:"time_format"`
	}
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	e.Message = a.Message
	e.Time_format = a.TimeFormat

	switch a.Level {
	case "DEBUG":
		e.Level = DEBUG
	case "INFO":
		e.Level = INFO
	case "WARN":
		e.Level = WARN
	case "ERROR":
		e.Level = ERROR
	case "FATAL":
		e.Level = FATAL
	case "UNKNOWN":
		e.Level = UNKNOWN
	default:
		e.Level = UNKNOWN
	}

	t, err := time.Parse(GetGoTimeFormat(a.TimeFormat), a.Time)
	if err != nil {
		return Errorf("entry time % (%): *%", a.Time, a.TimeFormat, err)
	}
	e.Time = t
	return nil
}

type Logger struct {
	out            *os.File
	err            *os.File
	jout           *os.File
	jformat        bool
	printer        *Printer
	color          bool
	jstarted       bool
	format         string
	time_format    string
	go_time_format string
	replacer       *strings.Replacer
	queue          chan *Entry
	numQueued      int
	maxQueueSize   int
	db             *sql.DB
	rawStmt        string
	insertOrder    [][2]string
}


const (
	// ALLOWED_FIELDS      = "dt, YYYY, MM, DD, hh, mm, ss, lvl, month, day"
	DEAFAULT_FORMAT = "lvl YYYY-MM-DD hh:mm:ss dt"
	// ALLOWED_TIME_FIELDS = "YYYY, MM, DD, hh, mm, ss, month, day"
	DEFAULT_TIME_FORMAT = "YYYY-MM-DD hh:mm:ss"
	// RFC3339                = "YYYY-MM-DDThh:mm:ssZhh:mm"
	// USA                    = "YYYY-MM-DDThhZM:mm:ssZhh:mm"
	// HUMAN                  = "DAY DD MONTH YYYY hh:mm:ss Zhh:mm"
	DEFAULT_GO_TIME_FORMAT = "2006-01-02 15:04:05"
)

func (l *Logger) Close() error {
	if l.jstarted {
		l.EndJson()
	}
	combined := ""
	if l.out != nil {
		if err := l.out.Close(); err != nil {
			combined += Sprintf("output %: %", l.out.Name(), err)
		}
	}
	if l.jout != nil {
		if err := l.jout.Close(); err != nil {
			combined += Sprintf("output %: %", l.out.Name(), err)
		}
	}
	if l.db != nil {
		if err := l.db.Close(); err != nil {
			combined += Sprintf("db: %", err)
		}
	}

	if combined != "" {
		return Errorf(combined)
	}
	return nil
}

func NewLogger(out *os.File) (*Logger, error) {
	l := new(Logger)
	l.out = out
	l.err = nil
	l.jout = nil
	l.format = DEAFAULT_FORMAT
	l.time_format = DEFAULT_TIME_FORMAT
	l.go_time_format = DEFAULT_GO_TIME_FORMAT
	l.printer = &Printer{
		Fprintf:  Fprintf,
		Fprintln: Fprintln,
		Fprint:   Fprint,
		Sprintf:  Sprintf,
		Sprint:   Sprint,
		Sprintln: Sprintln,
	}
	if IsTerminal(out.Fd()) {
		l.color = true
	}
	l.replacer = strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"\a", "\\\a",
		"\b", "\\\b",
		"\f", "\\\f",
		"\n", "\\\n",
		"\r", "\\\r",
		"\t", "\\\t",
		"\v", "\\\v",
	)
	l.maxQueueSize = 10
	l.queue = make(chan *Entry, l.maxQueueSize)
	return l, nil
}

func (l *Logger) SetErr(err *os.File) {
	l.err = err
}

func (l *Logger) SetFormat(format string) {
	l.format = format
}

func (l *Logger) SetDb(db *sql.DB) {
	l.db = db
}

func (l *Logger) SetStmt(Stmt string) error {
	if l.insertOrder != nil {
		return Errorf("insert order already set")
	}
	spi := strings.Index(Stmt, "(")
	if spi == -1 || spi == len(Stmt)-1 {
		return Errorf("invalid stmt: %", Stmt)
	}
	table := strings.TrimSpace(Stmt[:spi])
	Stmt = strings.TrimSpace(Stmt[spi+1:])
	Printf("table: %, Stmt: %\n", table, Stmt)
	f := strings.Split(Stmt, ",")
	Printf("f: %\n", f)
	if len(f) != 3 {
		return Errorf("invalid stmt (number of log columns = % > 3): %", len(f), Stmt)
	}

	sb := strings.Builder{}
	sb.WriteString("insert into " + table + "(")
	for i := 0; i < len(f); i++ {
		pari := strings.Index(f[i], "(")
		if pari == len(f[i])-1 {
			return Errorf("invalid stmt: %s", Stmt)
		}
		if pari != -1 {
			col := strings.TrimSpace(f[i][:pari])
			cols := strings.Split(col, ":")
			if len(cols) != 2 {
				return Errorf("invalid stmt: %s", Stmt)
			}

			ord := strings.TrimSpace(cols[0])
			val := strings.TrimSpace(cols[1])
			sp := f[i][pari+1:]
			pariend := strings.Index(sp, ")")
			if pariend == -1 {
				return Errorf("invalid stmt: %s", Stmt)
			}
			sp = strings.TrimSpace(sp[:pariend])
			switch ord {
			case "level":
				if ToLower(sp) == "string" {
					l.insertOrder = append(l.insertOrder, [2]string{"level", "string"})
				} else {
					l.insertOrder = append(l.insertOrder, [2]string{"level", "number"})
				}
			case "time":
				if ToLower(sp) != "unix" {
					l.insertOrder = append(l.insertOrder, [2]string{"time", sp})
				} else {
					l.insertOrder = append(l.insertOrder, [2]string{"time", "unix"})
				}
			case "message":
				l.insertOrder = append(l.insertOrder, [2]string{"message", ""})
			default:
				return Errorf("invalid stmt: %s", Stmt)
			}
			sb.WriteString(val)
		} else {
			f := strings.TrimSuffix(f[i], ")")
			col := strings.Split(f, ":")
			if len(col) != 2 {
				return Errorf("invalid stmt: %s", Stmt)
			}
			ord := strings.TrimSpace(col[0])
			val := strings.TrimSpace(col[1])
			switch ord {
			case "level":
				l.insertOrder = append(l.insertOrder, [2]string{"level", "number"})
			case "time":
				l.insertOrder = append(l.insertOrder, [2]string{"time", "unix"})
			case "message":
				l.insertOrder = append(l.insertOrder, [2]string{"message", ""})
			default:
				return Errorf("invalid stmt: %s", Stmt)
			}

			sb.WriteString(val)
		}
		if i < len(f)-1 {
			sb.WriteString(",")
		}
	}
	sb.WriteString(") values ")
	l.rawStmt = sb.String()
	Printf("rawStmt: %\norder: %\n", l.rawStmt, l.insertOrder)
	return nil
}

func (l *Logger) prepareJson() error {
	if l.jout == nil {
		return Errorf("json output is not set")
	}
	//seek the end and start reading backwards, if we reach the beggining of the file without finding the "]}" sequence, we assume the file is empty
	k := int64(5)
	bhere := -1
	stat, err := l.jout.Stat()
	if err != nil {
		return err
	}
	size := stat.Size()
	if size == 0 {
		return nil
	}
	for {
		buf := make([]byte, k)
		_, err = l.jout.ReadAt(buf, size-k)
		if err != nil {
			return err
		}
		bhere = bytes.Index(buf, []byte("]"))
		Printf("bhere = %\n", bhere)
		if bhere != -1 {
			l.jout.Truncate(size - int64((len(buf) - bhere)))
			l.jout.Seek(0, io.SeekEnd)
			l.jstarted = true
			break
		}
		k *= 2
	}
	return nil
}

func (l *Logger) SetJsonFile(filename string, formatted bool) error {
	if l.jout != nil {
		return Errorf("json output is already set")
	}
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	l.jout = f

	if err = l.prepareJson(); err != nil {
		return err
	}
	l.jformat = formatted
	return nil
}

func (l *Logger) SetJsonOutput(jout *os.File, formatted bool) error {
	if l.jout != nil {
		return Errorf("json output is already set")
	}
	l.jout = jout
	l.jformat = formatted
	return nil
}

func (l *Logger) SetTimeFormat(format string) {
	l.time_format = format
	l.go_time_format = GetGoTimeFormat(format)
}

func GetGoTimeFormat(format string) string {
	g := strings.ReplaceAll(format, "YYYY", "2006")
	g = strings.ReplaceAll(g, "MM", "01")
	g = strings.ReplaceAll(g, "DD", "02")
	hour := "15"
	if strings.Contains(g, "PM") {
		hour = "03"
	}
	g = strings.ReplaceAll(g, "hh", hour)
	g = strings.ReplaceAll(g, "mm", "04")
	g = strings.ReplaceAll(g, "ss", "05")
	g = strings.ReplaceAll(g, "month", "Jan")
	g = strings.ReplaceAll(g, "day", "Mon")
	return g
}

func (l *Logger) Jsonf(lvl Level, format string, data ...any) error {
	if l.jout == nil {
		return Errorf("json output is not set")
	}
	buff := strings.Builder{}
	if !l.jstarted {
		l.jstarted = true
		if l.jformat {
			buff.WriteString("{\n  \"logs\": [\n")
		} else {
			buff.WriteString("{\"logs\":[")
		}
	} else {
		buff.WriteString(",")
		if l.jformat {
			buff.WriteString("\n")
		}
	}
	if l.jformat {
		buff.WriteString(Sprintf("    _{\n      \"level\": \"%\",\n", lvl.String()))
		buff.WriteString(Sprintf("      \"times_format\": \"%\",\n", l.time_format))
		buff.WriteString(Sprintf("      \"time\": \"%\",\n", l.parseTime(time.Now())))
		msg := l.replacer.Replace(l.printer.Sprintf(format, data...))
		buff.WriteString(Sprintf("      \"message\": \"%\"", msg))
		buff.WriteString("\n    }")
	} else {
		buff.WriteString(Sprintf("{ \"level\": \"%\", ", lvl.String()))
		buff.WriteString(Sprintf("\"time_format\": \"%\",", l.time_format))
		buff.WriteString(Sprintf("\"time\": \"%\",", l.parseTime(time.Now())))
		buff.WriteString(Sprintf("\"message\": \"%\"", l.replacer.Replace(l.printer.Sprintf(format, data...))))
		buff.WriteString("}")
	}
	if _, err := l.jout.WriteString(buff.String()); err != nil {
		return err
	}
	return nil
}

func (l *Logger) EndJson() error {
	if l.jout == nil {
		return Errorf("json output is not set")
	}
	if l.jstarted {
		l.jstarted = false
		if l.jformat {
			_, err := l.jout.WriteString("\n  ]\n}")
			return err
		} else {
			_, err := l.jout.WriteString("]}")
			return err
		}
	}
	return nil
}

func (l *Logger) parseTime(t time.Time) string {
	return t.Format(l.go_time_format)
}

func (l *Logger) SetPrinter(p *Printer) {
	l.printer = p
}

func (l *Logger) SetFormatters(printf func(io.Writer, string, ...any) (int, error), println, print func(io.Writer, ...any) (int, error)) {
	l.printer.Fprintf = printf
	l.printer.Fprintln = println
	l.printer.Fprint = print
}

func (l *Logger) SetSprinters(sprintf func(string, ...any) string, sprint func(...any) string, sprintln func(...any) string) {
	l.printer.Sprintf = sprintf
	l.printer.Sprint = sprint
	l.printer.Sprintln = sprintln
}

func (l *Logger) SetFmtPrinter() {
	l.printer = &Printer{
		Fprintf:  fmt.Fprintf,
		Fprintln: fmt.Fprintln,
		Fprint:   fmt.Fprint,
		Sprintf:  fmt.Sprintf,
		Sprint:   fmt.Sprint,
		Sprintln: fmt.Sprintln,
	}
}

// func validateFormat(format string) error {
// 	if format == "" {
// 		return Errorf("format is empty")
// 	}
// 	f := strings.Fields(format)
// 	if len(f) == 0 {
// 		return Errorf("format is empty")
// 	}
// 	for _, field := range f {
// 		if !strings.Contains(ALLOWED_FIELDS, field) {
// 			return Errorf("invalid field: %", field)
// 		}
// 	}
// 	return nil
// }

func (l *Logger) build(lvl Level, format string, data ...any) string {
	dt := l.printer.Sprintf(format, data...)
	year := strconv.Itoa(time.Now().Year())
	month := strconv.Itoa(int(time.Now().Month()))
	monthName := time.Now().Month().String()
	day := strconv.Itoa(time.Now().Day())
	dayName := time.Now().Weekday().String()
	hour := strconv.Itoa(time.Now().Hour())
	minute := strconv.Itoa(time.Now().Minute())
	second := strconv.Itoa(time.Now().Second())
	holder := strings.ReplaceAll(l.format, "YYYY", year)
	holder = strings.ReplaceAll(holder, "MM", month)
	holder = strings.ReplaceAll(holder, "DD", day)
	holder = strings.ReplaceAll(holder, "hh", hour)
	holder = strings.ReplaceAll(holder, "mm", minute)
	holder = strings.ReplaceAll(holder, "ss", second)
	holder = strings.ReplaceAll(holder, "month", monthName)
	holder = strings.ReplaceAll(holder, "day", dayName)
	holder = strings.ReplaceAll(holder, "dt", dt)
	if l.color {
		holder = strings.ReplaceAll(holder, "lvl", lvl.Output())
	} else {
		holder = strings.ReplaceAll(holder, "lvl", "["+lvl.String()+"] ")
	}
	return holder
}

func (l *Logger) Logf(degree Level, format string, data ...any) error {
	_, err := l.printer.Fprintf(l.out, l.build(degree, format, data...))
	return err
}

func (l *Logger) Logln(degree Level, data ...any) error {
	if l.err != nil && (degree == ERROR || degree == FATAL) {
		_, err := l.printer.Fprintln(l.err, l.build(degree, gen_format(data...), data...))
		return err
	}
	_, err := l.printer.Fprintln(l.out, l.build(degree, gen_format(data...), data...))
	return err
}

func (l *Logger) Log(degree Level, data ...any) error {
	_, err := l.printer.Fprint(l.out, data...)
	return err
}

func (l *Logger) Enqueue(entry *Entry) error {
	if l.numQueued < l.maxQueueSize {
		select {
		case l.queue <- entry:
			l.numQueued++
		default:
			dropEntry := <-l.queue
			l.queue <- dropEntry
		}
	} else {
		return Errorf("Queue is full")
	}
	return nil
}

func (l *Logger) LogQueue(degree Level, data ...any) error {
	entry := &Entry{
		Level:   degree,
		Message: l.printer.Sprint(data...),
		Time:    time.Now(),
	}
	return l.Enqueue(entry)
}

func (l *Logger) LogQueuef(degree Level, format string, data ...any) error {
	entry := &Entry{
		Level:   degree,
		Message: l.printer.Sprintf(format, data...),
		Time:    time.Now(),
	}
	return l.Enqueue(entry)
}

func (l *Logger) ReportQueue() {
	tmpqueue := make([]*Entry, 0, l.numQueued)
	for {
		entry := l.GetEntry()
		if entry == nil {
			break
		}
		tmpqueue = append(tmpqueue, entry)
		l.printer.Fprintln(l.out, entry)
	}
	for _, entry := range tmpqueue {
		l.Enqueue(entry)
	}
}

func (l *Logger) QueueSize() int {
	return l.maxQueueSize
}

func (l *Logger) NumQueued() int {
	return l.numQueued
}

func (l *Logger) GetEntry() *Entry {
	select {
	case entry := <-l.queue:
		l.numQueued--
		return entry
	default:
		return nil
	}
}

func (l *Logger) CommitQueue() (int, error) {
	if l.NumQueued() == 0 {
		return 0, nil
	}
	tx, err := l.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := strings.Builder{}
	q.WriteString(l.rawStmt + "(?, ?, ?)")
	vals := make([]any, 0, l.maxQueueSize*len(l.insertOrder))
	for {
		entry := l.GetEntry()
		if entry == nil {
			break
		}
		for _, field := range l.insertOrder {
			switch field[0] {
			case "message":
				vals = append(vals, entry.Message)
			case "level":
				if field[1] == "string" {
					vals = append(vals, entry.Level.String())
				} else {
					vals = append(vals, int(entry.Level))
				}
			case "time":
				if field[1] == "unix" {
					vals = append(vals, entry.Time.Unix())
				} else {
					vals = append(vals, entry.Time.Format(GetGoTimeFormat(field[1])))
				}
			}
		}
		if l.NumQueued() > 0 {
			q.WriteString(",(?, ?, ?)")
		}
	}
	r, err := tx.Exec(q.String(), vals...) // prepares, executes, closes internally
	if err != nil {
		return 0, err
	}
	rf, err := r.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(rf), tx.Commit()
}

// func (l *Logger) CommitQueue0() (int, error) {
// 	rowsAffected := 0
// 	for {
// 		entry := l.GetEntry()
// 		if entry == nil {
// 			break
// 		}
// 		args := make([]any, 0, len(l.insertOrder))
// 		Printf("len(l.insertOrder)=% l.insertOrder=%\n", len(l.insertOrder), l.insertOrder)
// 		for _, field := range l.insertOrder {
// 			Printf("field=%\n", field)
// 			switch {
// 			case strings.HasPrefix(ToLower(field), "message"):
// 				args = append(args, entry.Message)
// 			case strings.HasPrefix(ToLower(field), "level"):
// 				rest := field[5:]
// 				if rest == "" {
// 					args = append(args, int(entry.Level))
// 				} else {
// 					if strings.Contains(ToLower(rest), "string") {
// 						args = append(args, entry.Level.String())
// 					} else {
// 						args = append(args, int(entry.Level))
// 					}
// 				}
// 			case strings.HasPrefix(ToLower(field), "time"):
// 				rest := field[4:]
// 				Printf("the rest brefor processing=%\n", rest)
// 				if rest == "" {
// 					args = append(args, entry.Time.Unix())
// 				} else {
// 					if rest[0] == '(' {
// 						rest = rest[1:]
// 						for i := 0; i < len(rest); i++ {
// 							if rest[i] == ')' {
// 								rest = rest[:i]
// 								break
// 							}
// 						}
// 						if rest != "" {
// 							Printf("the rest=%\n", rest)
// 							args = append(args, entry.Time.Format(GetGoTimeFormat(rest)))
// 						} else {
// 							args = append(args, entry.Time.Unix())
// 						}
// 					}
// 				}
// 			}
// 		}
// 		Printf("len(args)=% args: %\n", len(args), args)
// 		r, err := l.insertStmt.Exec(args...)
// 		if err != nil {
// 			return rowsAffected, err
// 		}
// 		n, err := r.RowsAffected()
// 		rowsAffected += int(n)
// 		if err != nil {
// 			return rowsAffected, err
// 		}
// 	}
// 	return rowsAffected, nil
// }

type Level int

func (d Level) String() string {
	switch d {
	case DEBUG:
		return "DEBUG"
	case INFO:
		return "INFO"
	case WARN:
		return "WARN"
	case ERROR:
		return "ERROR"
	case FATAL:
		return "FATAL"
	case UNKNOWN:
		return "UNKNOWN"
	default:
		return strconv.Itoa(int(d))
	}
}

func (d Level) Output() string {
	switch d {
	case DEBUG:
		return Yellows("[DEBUG] ")
	case INFO:
		return Blues("[INFO] ")
	case WARN:
		return Oranges("[WARN] ")
	case ERROR:
		return Reds("[ERROR] ")
	case FATAL:
		return Oranges("[FATAL] ")
	// case UNKNOWN:
	default:
		return ""
	}
}

const (
	DEBUG Level = iota
	INFO
	WARN
	ERROR
	FATAL
	UNKNOWN
)

func Logln(degree Level, data ...any) {
	Logf(degree, Sprintln(data...))
}

func Logf(degree Level, format string, data ...any) {
	switch degree {
	case DEBUG:
		debugf(format, data...)
	case INFO:
		infof(format, data...)
	case WARN:
		warnf(format, data...)
	case ERROR:
		errorf(format, data...)
	case FATAL:
		fatalf(format, data...)
	case UNKNOWN:
		panic("Unknown log level: " + degree.String())
	}
}

func debugf(format string, data ...any) {
	pc, file, line, ok := runtime.Caller(2)
	pref := "[DEBUG] "
	if ok {
		pref = Sprintf("[DEBUG] %:%:% ", file, pc, line)
	}
	if IsTerm {
		Printf(Yellows(pref)+format, data...)
	} else {
		Printf(pref+format, data...)
	}
}

func warnf(format string, data ...any) {
	if IsTerm {
		Printf(Oranges("[Warn] ")+format, data...)
	} else {
		Printf("[Warn] "+format, data...)
	}
}

func fatalf(format string, data ...any) {
	if IsTerm {
		Printf(Reds("[Fatal] ")+format, data...)
	} else {
		Printf("[Fatal] "+format, data...)
	}
	os.Exit(1)
}

// Error is similair to Print but appends a red "[Error] " at the beggining
func Error(a ...any) {
	if IsTerm {
		Print(append([]any{Reds("[Error]")}, a...)...)
	} else {
		Print(append([]any{"[Error]"}, a...)...)
	}
}

// Errorf is similair to Printf but appends a red "[Error] " at the beggining
func errorf(format string, data ...any) {
	if IsTerm {
		Printf(Reds("[Error] ")+format, data...)
	} else {
		Printf("[Error] "+format, data...)
	}
}

// Errorln is similair to Println but appends a red "[Error] " at the beggining
func Errorln(a ...any) {
	if IsTerm {
		Println(append([]any{Reds("[Error]")}, a...)...)
	} else {
		Println(append([]any{"[Error]"}, a...)...)
	}
}

// IsError prints if the error isn't nil then returns the error to be handled. just too lazy to rewrite Errorln after each error
func IsError(err error) error {
	if err != nil {
		Errorln(err)
	}
	return err
}

// Success is similair to Print but appends a green "[Success] " at the beggining
func Success(a ...any) {
	if IsTerm {
		Print(append([]any{Greens("[Success]")}, a...)...)
	} else {
		Print(append([]any{"[Success]"}, a...)...)
	}
}

// successf is similair to Printf but appends a green "[Success] " at the beggining
func successf(format string, data ...any) {
	if IsTerm {
		Printf(Greens("[Success]  ")+format, data...)
	} else {
		Printf("[Success]  "+format, data...)
	}
}

// Successln is similair to Println but appends a green "[Success] " at the beggining
func Successln(a ...any) {
	if IsTerm {
		Println(append([]any{Greens("[Success]")}, a...)...)
	} else {
		Println(append([]any{"[Success]"}, a...)...)
	}
}

// Info is similair to Print but appends a blue "[Info] " at the beggining
func Info(a ...any) {
	if IsTerm {
		Print(append([]any{Blues("[Info]")}, a...)...)
	} else {
		Print(append([]any{"[Info]"}, a...)...)
	}
}

// infof is similair to Printf but appends a blue "[Info] " at the beggining
func infof(format string, data ...any) {
	if IsTerm {
		Printf(Blues("[Info]  ")+format, data...)
	} else {
		Printf("[Info]  "+format, data...)
	}
}

// Infoln is similair to Println but appends a blue "[Info] " at the beggining
func Infoln(a ...any) {
	if IsTerm {
		Println(append([]any{Blues("[Info]")}, a...)...)
	} else {
		Println(append([]any{"[Info]"}, a...)...)
	}
}

// Prints the data in the specified literal color from r(ed) g(reen) b(lue)
func Colorlitln(r uint8, g uint8, b uint8, data ...any) {
	holder := Sprintln(data...)
	if IsTerm {
		Printf(Rgb(r, g, b)+"%"+Reset(), holder)
	} else {
		Printf("%", holder)
	}
}

// Prints the data in the specified Color
func Colorln(c Color, data ...any) (int, error) {
	holder := Sprintln(data...)
	if IsTerm {
		return Printf(c.String()+"%\n", holder)
	}
	return Printf("%\n", holder)
}

type Pc int

const (
	NONE Pc = iota
	DEREF
	PTR
)

// Prints the data into the writer out
func Fprint(out io.Writer, a ...any) (int, error) {
	return Fprintf(out, gen_format(a...), a...)
}

// Prints the data into the writer out in a formatted string
func Fprintf(out io.Writer, format string, a ...any) (int, error) {
	data := Sprintf(format, a...)
	n, serr := out.Write([]byte(data))
	if serr != nil || n != len(data) {
		return n, errors.New(Sprintf("Couldn't print because: %!=% or %", n, len(data), serr))
	}
	return n, nil
}

// Prints the data into the writer out with an appended newline
func Fprintln(out io.Writer, a ...any) (int, error) {
	return Fprintf(out, gen_format(a...)+"\n", a...)
}

/*
Scanning is not supported yet

	func Fscan(in io.Reader, a ...any) error {
		return Fscanf(in, gen_format(a...), a...)
	}

	func Fscanln(in io.Reader, a ...any) error {
		return Fscanf(in, gen_format(a...), a...)
	}

	func Fscanf(in io.Reader, a ...any) error {
		out := make([]byte, 2048)
		err := read(in, &out)
		if err != nil {
			return err
		}
		return nil
	}

	func Mscanf(in io.Reader, output *string) error {
		out := make([]byte, 2048)
		err := read(in, &out)
		if err != nil {
			return err
		}
		*output = string(out)
		return nil
	}

	func read(in io.Reader, data *[]byte) error {
		n, serr := in.Read(*data)
		if serr != nil {
			content, err := Sprint("Couldn't scan because: %\n read just % bytes.", serr, n)
			return errors.New(content + err.Error())
		}
		(*data)[n-1] = 0
		return nil
	}
*/

// Sprint formats the provided data into a string
func Sprint(a ...any) string {
	s, err := interpol(gen_format(a...), a...)
	if err != nil {
		panic(err)
	}
	return s
}

// Sprintf formats the provided data a according to the format string
func Sprintf(format string, a ...any) string {
	s, err := interpol(format, a...)
	if err != nil {
		panic(err)
	}
	return s
}

// Sprint formats the provided data a according to the format string appending a newline at the end
func Sprintln(a ...any) string {
	f := gen_format(a...)
	sh, err := interpol(f, a...)
	if err != nil {
		panic(err)
	}
	return sh + "\n"
}

// Println prints the data into the standered output with an appended newline
func Println(a ...any) (int, error) {
	return Fprintln(os.Stdout, a...)
}

// Printf prints the data into the standered output in a formatted way
func Printf(format string, a ...any) (int, error) {
	return Fprintf(os.Stdout, format, a...)
}

// Print prints the data into the standered output in a formatted way
func Print(a ...any) (int, error) {
	return Fprint(os.Stdout, a...)
}

// countf counts the number of % in a string, it returns the number of % relevent to formatting and an array of indices of %% which are not relevent to formatting but should be proccessed into one %
func countf(f []rune) (int, []int, error) {
	l := len(f)
	if l == 0 {
		return 0, []int{}, nil
	}
	count := 0
	ind := []int{}
	for i := 0; i < l; i++ {
		if f[i] == '%' {
			if i < l-1 && f[i+1] == '%' {
				ind = append(ind, i)
				i++
				continue
			} else {
				count++
			}
		}
		if f[i] == '{' && i > 0 && f[i-1] != '_' {
			return 0, nil, Errorf("found relevent '{' in '%' processing.")
		}
	}
	return count, ind, nil
}

// reduce process the %% in string f according to the indeces ind that should be provided by countf to reduce then into one %
func reduce(f []rune, ind []int) string {
	holder := []rune{}
	old := 0
	for _, here := range ind {
		holder = append(holder, f[old:here]...)
		old = here + 1
	}
	holder = append(holder, f[old:]...)
	return string(holder)
}

// raw_reduce assumes that there is no operative % and { in the string, just escaped ones with %%
func raw_reduce(f string) string {
	h := []rune(f)
	res := []rune{}
	l := len(h)
	for i := 0; i < l; i++ {
		if h[i] == '%' {
			res = append(res, '%')
			i++
			continue
		}
		if h[i] == '_' && i < l-1 && h[i+1] == '{' {
			res = append(res, '{')
			i++
			continue
		}
		res = append(res, h[i])
	}
	return string(res)
}

const (
	SIMPLE = iota
	POS
	PER
)

func interpol(f string, a ...any) (string, error) {
	mode := SIMPLE
	b := []byte(f)
	l := len(b)
	for i := 0; i < l; i++ {
		if b[i] == '%' {
			if i == l-1 {
				mode = PER
				break
			}
			if i < l-1 && b[i+1] != '%' {
				mode = PER
				break
			} else {
				i++
				continue
			}
		}
		if b[i] == '{' && (i == 0 || b[i-1] != '_') {
			mode = POS
			break
		}
	}
	
	switch mode {
	case SIMPLE:
		if len(a) > 0 {
			return f, Errorf("No formating but % data provided.", len(a))
		}
		return raw_reduce(f), nil
	case PER:
		return per_print(f, a...)
	case POS:
		return pos_print(f, a...)
	default:
		panic("UNREACHABLE")
	}
}

// per_print iterates the string f to proccess the data array a and bake it all into one string for the case of using %
func per_print(f string, a ...any) (string, error) {
	holder := []rune(f)
	c, ind, err := countf(holder)
	if err != nil {
		return f, err
	}
	if c == 0 && len(a) == 0 {
		return reduce(holder, ind), nil
	}
	if len(f) == 0 {
		return "", errors.New("empty format string")
	}
	data := ""
	msg := []rune{}
	n := 0
	i := 0
	l := len(holder)
	deref := false
	for ; i < l; i++ {
		if holder[i] == '_' && i < l-1 && holder[i+1] == '{' {
			msg = append(msg, '{')
			i++
			continue
		}
		if holder[i] == '%' {
			if i < l-1 {
				if holder[i+1] == '%' {
					msg = append(msg, holder[i])
					i++
					continue
				}
			}
			if n >= len(a) {
				data += string(msg)
				data += string(f[i])
				hold := Sprintf("(<=ex-error %(%%)>%(args))", n+1, len(a))
				data += hold + string(holder[i+1:])
				err := "Unmatched number of %% and data: %%=% data=% too few data"
				sh := Sprintf(err, n+1, len(a))
				return data, errors.New(sh)
			}
			data += string(msg)
			msg = []rune{}
			hold, err := format(a[n], deref)
			if err != nil {
				data += string(msg)
				data += string(f[i])
				holder := Sprintf("(<=%-error)", err.Error()[:5])
				data += holder + f[i+1:]
				return data, err
			}
			data += hold
			if deref {
				deref = false
			}
			n++
			continue
		}
		if holder[i] == '*' && i < l-1 && holder[i+1] == '%' {
			deref = true
			continue
		}
		msg = append(msg, holder[i])
	}
	if len(msg) > 0 {
		data += string(msg)
	}
	if n != len(a) {
		sh := Sprintf("Unmatched number of %% and data: %<% too much data", n, len(a))
		holder := Sprintf("(<=be-[Error]  %(%%)<%(args))", n, len(a))
		return data + holder, errors.New(sh)
	}
	return data, nil
}

// format is a layer between having a data interface a and a reflect.Value v for format_v
func format(a any, deref bool) (string, error) {
	return format_v(reflect.ValueOf(a), deref)
}

// format_v stringefies the data stored in reflec.Value v to be baked into the resulted string of interpol
func format_v(v reflect.Value, deref bool) (string, error) {
	//println(v.Kind().String())
	var perr error = nil
	switch v.Kind() {
	case reflect.Pointer:
		if !deref {
			vptr := v.Pointer()
			if vptr != 0 {
				return "0x" + strconv.FormatUint(uint64(vptr), 16), nil
			} else {
				return "<nil>", nil
			}
		} else {
			if v.Elem().Kind() == reflect.Struct {
				str := v.MethodByName("String")
				if str.IsValid() {
					vstr := str.Call(nil)
					if len(vstr) == 0 {
						return "", errors.New("Method String doesn't return shit")
					}
					if vstr[0].Kind() != reflect.String {
						return "", errors.New("Method String returns shit that isn't string")
					}
					return vstr[0].String(), nil
				}
				err := v.MethodByName("Error")
				if err.IsValid() {
					verr := err.Call(nil)
					if len(verr) == 0 {
						return "", errors.New("Method Error doesn't return shit")
					}
					if verr[0].Kind() != reflect.String {
						return "", errors.New("Method Error returns shit that isn't string")
					}
					return verr[0].String(), nil
				}
				sh, ferr := format_v(v.Elem(), false)
				return "&(" + sh + ")", ferr
			} else {
				sh, ferr := format_v(v.Elem(), false)
				return sh, ferr
			}
		}
	case reflect.Interface:
		return format_v(v.Elem(), deref)
	case reflect.String:
		if deref {
			perr = errors.New("Deref tried to deref a string")
		}
		return v.String(), perr
	case reflect.Float32:
		if deref {
			perr = errors.New("Deref tried to deref a Float32")
		}
		return strconv.FormatFloat(v.Float(), 'g', -1, 32), perr
	case reflect.Float64:
		if deref {
			perr = errors.New("Deref tried to deref a Float64")
		}
		return strconv.FormatFloat(v.Float(), 'g', -1, 64), perr
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if deref {
			perr = errors.New("Deref tried to deref an Int")
		}
		return strconv.FormatInt(v.Int(), 10), perr
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if deref {
			perr = errors.New("Deref tried to deref an Uint")
		}
		return strconv.FormatUint(v.Uint(), 10), perr
	case reflect.Func:
		if deref {
			return strip_name(runtime.FuncForPC(v.Pointer()).Name()), perr
		}

		return "0x" + strconv.FormatUint(uint64(v.Pointer()), 16), perr
	case reflect.Struct:
		if deref {
			perr = errors.New("Deref tried to deref a Struct")
		}
		str := v.MethodByName("String")
		if str.IsValid() {
			vstr := str.Call(nil)
			if len(vstr) == 0 {
				return "", errors.New("Method String doesn't return shit")
			}
			if vstr[0].Kind() != reflect.String {
				return "", errors.New("Method String returns shit that isn't string")
			}
			return vstr[0].String(), nil
		}
		err := v.MethodByName("Error")
		if err.IsValid() {
			verr := err.Call(nil)
			if len(verr) == 0 {
				return "", errors.New("Method Error doesn't return shit")
			}
			if verr[0].Kind() != reflect.String {
				return "", errors.New("Method Error returns shit that isn't string")
			}
			return verr[0].String(), nil
		}
		s := "{"
		tv := v.Type()
		n := tv.NumField()
		for i := 0; i < n; i++ {
			if i == 0 {
				sh, ferr := format_v(v.Field(i), false)
				if ferr != nil {
					return s + sh, ferr
				}
				s += sh
				continue
			}
			sh, ferr := format_v(v.Field(i), false)
			if ferr != nil {
				return s + sh, ferr
			}
			s += ", " + sh
		}
		return s + "}", perr
	case reflect.Array, reflect.Slice:
		if deref {
			perr = errors.New("Deref tried to deref an Array")
		}
		s := "["
		for i := 0; i < v.Len(); i++ {
			if i == 0 {
				sh, ferr := format_v(v.Index(i), false)
				if ferr != nil {
					return s + sh, ferr
				}
				s += sh
				continue
			}
			sh, ferr := format_v(v.Index(i), deref)
			if ferr != nil {
				return s + sh, ferr
			}
			s += ", " + sh
		}
		s += "]"
		return s, perr
	case reflect.Map:
		if deref {
			perr = errors.New("Deref tried to deref a Map")
		}
		s := "map["
		if v.Len() == 0 {
			return s + "]", nil
		}
		for i, kv := range v.MapKeys() {
			if i == 0 {
				sh, serr := format_v(kv, false)
				if serr != nil {
					return s, serr
				}
				vsh, vserr := format_v(v.MapIndex(kv), false)
				if vserr != nil {
					return s, vserr
				}
				s += sh + ":" + vsh
				continue
			}
			sh, serr := format_v(kv, false)
			if serr != nil {
				return s, serr
			}
			vsh, vserr := format_v(v.MapIndex(kv), false)
			if vserr != nil {
				return s, vserr
			}
			s += ", " + sh + ":" + vsh
		}
		return s + "]", perr
	case reflect.Bool:
		if deref {
			perr = errors.New("Deref tried to deref a Map")
		}
		if v.Bool() {
			return "true", perr
		}
		return "false", perr
	case reflect.Invalid:
		return "<nil>", perr
	}
	return "", nil
}

// Gen_format exposes gen_format for debugging
func Gen_format(a ...any) string {
	return gen_format(a...)
}

// gen_format generates the formatting string for the array of data a
func gen_format(a ...any) string {
	s := ""
	for i, ar := range a {
		if i == 0 {
			if reflect.ValueOf(ar).Kind() == reflect.Pointer {
				s += "*%"
			} else {
				s += "%"
			}
			continue
		}
		if reflect.ValueOf(ar).Kind() == reflect.Pointer {
			s += " *%"
		} else {
			s += " %"
		}
	}
	return s
}

// Errorf is akin of fmt.Errorf, it creates an error from the formatinf string f and the array of data a
func Errorf(format string, a ...any) error {
	return errors.New(Sprintf(format, a...))
}

// strip_name is used to get the name of functions/methods/structs without the parant module
func strip_name(s string) string {
	l := len(s)
	i := l - 1
	for ; i >= 0; i-- {
		if s[i] == '.' {
			break
		}
	}
	if i != l-1 {
		return s[i+1:]
	}
	return s
}

type Brace struct {
	Pos   int
	Size  int
	Count int
	Deref bool
}

type Braces struct {
	Ins       []Brace
	Max       int
	Not_empty bool
}

// braces gets all teh instances of used {n}
func braces(f string) (Braces, error) {
	it := Braces{}
	r := []rune(f)
	l := len(r)
	i := 0
	deref := false
	for ; i < l; i++ {
		if r[i] == '%' {
			if i == l-1 || r[i+1] != '%' {
				return Braces{}, Errorf("found %% mixed in at: %", i)
			}
			i++
			continue
		}
		if r[i] == '*' && i < l-1 && r[i+1] == '{' {
			deref = true
			continue
		}
		if r[i] == '{' && (i == 0 || i > 0 && r[i-1] != '_') {
			hold := Brace{Pos: i, Deref: deref, Size: 1}
			if deref {
				deref = false
				hold.Pos--
				hold.Size++
			}
			if i == l-1 {
				return Braces{}, Errorf("didn't close brace at: %", i)
			}
			i++
			nhold := []rune{}
			for ; i < l && r[i] == ' '; i++ {
				hold.Size++
			}
			for ; i < l; i++ {
				if r[i] == ' ' || r[i] == '}' {
					break
				}
				hold.Size++
				nhold = append(nhold, r[i])
			}
			for ; i < l && r[i] == ' '; i++ {
				hold.Size++
			}
			if i == l || r[i] != '}' {
				return Braces{}, Errorf("didn't close brace at: %", i)
			}
			hold.Size++
			n, err := strconv.Atoi(string(nhold))
			if err != nil {
				return Braces{}, Errorf("found weird stuff in braces at: % , found %", i-2, strconv.Quote(string(nhold)))
			}
			hold.Count = n
			if it.Max < n {
				it.Max = n
			}
			it.Ins = append(it.Ins, hold)
			it.Not_empty = true
		}
	}
	return it, nil
}

// pos_print formats the data into the string using the {n} fromat to use fewer data instances
func pos_print(f string, a ...any) (string, error) {
	if f == "" {
		return "", nil
	}
	in, err := braces(f)
	if err != nil {
		return f, err
	}
	if !in.Not_empty {
		return f, nil
	}
	if in.Max != len(a)-1 {
		return f, Errorf("Mismatch between formatting and values: %(values needed) != %(values provided)", in.Max+1, len(a))
	}
	sa := map[int]string{}
	for i, av := range a {
		str, err := format(av, false)
		if err != nil {
			return f, err
		}
		sa[i] = str
	}
	res := ""
	from := 0
	for i := 0; i < len(in.Ins); i++ {
		str := ""
		if in.Ins[i].Deref {
			str, err = format(a[in.Ins[i].Count], true)
			if err != nil {
				return f, err
			}
		} else {
			str = sa[in.Ins[i].Count]
		}
		res += f[from:in.Ins[i].Pos]
		res += str
		from = in.Ins[i].Pos + in.Ins[i].Size
	}
	if from <= len(f)-1 {
		res += f[from:]
	}
	// fmt.Println("res:", res)
	// fmt.Println("redused res:", raw_reduce(res))

	return raw_reduce(res), nil
}

// ToLower is just a simpler version of strings.ToLower
func ToLower(s string) string {
	if s == "" {
		return ""
	}
	res := []rune{}
	diff := 'a' - 'A'
	for _, v := range []rune(s) {
		if v <= 'Z' && v >= 'A' {
			res = append(res, v-diff)
		} else {
			res = append(res, v)
		}
	}
	return string(res)
}

// ToUpper is just a simpler version of strings.ToUpper
func ToUpper(s string) string {
	if s == "" {
		return ""
	}
	res := []rune{}
	diff := 'a' - 'A'
	for _, v := range []rune(s) {
		if v <= 'z' && v >= 'a' {
			res = append(res, v+diff)
		} else {
			res = append(res, v)
		}
	}
	return string(res)
}
