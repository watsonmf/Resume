// Package fdlogger provides a simple structured logger with log levels and context support.
package fdlogger

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	yaml "github.com/goccy/go-yaml"

	"github.com/mattn/go-isatty"
)

type logLevel int

// Fields represents a set of key-value pairs to be included in log messages
type Fields map[string]interface{}

const (
	// DEBUG is the most verbose log level
	DEBUG logLevel = iota
	// INFO is the default log level
	INFO
	// WARNING is for warning messages. WARNING and ERROR are sent to stderr.
	WARNING
	// ERROR is for error messages
	ERROR

	defaultLogLevel = INFO
)

var (
	colorRed       = "\033[1;31m"
	colorGreen     = "\033[1;32m"
	colorYellow    = "\033[1;33m"
	colorCyan      = "\033[0;36m"
	colorComponent = "\033[2;35m"
	colorNoneOut   = "\033[0m"
	colorNoneErr   = "\033[0m"
)

type logMessage struct {
	component   *string
	msg         string
	logLevel    logLevel
	extraFields []any
}

// Logger is a simple structured logger with log levels and context support
type Logger struct {
	wg        *sync.WaitGroup
	component *string
	out       io.Writer
	err       io.Writer
	file      *os.File
	level     logLevel
	log       chan *logMessage
	ctx       context.Context
	cancel    context.CancelFunc
}

// New creates a new Logger with default settings
func New(ctx context.Context) *Logger {
	ctx, cancel := context.WithCancel(ctx)
	newLogger := &Logger{
		wg:     &sync.WaitGroup{},
		out:    os.Stdout,
		err:    os.Stderr,
		file:   nil,
		level:  defaultLogLevel,
		log:    make(chan *logMessage, 50),
		ctx:    ctx,
		cancel: cancel,
	}

	newLogger.start()

	return newLogger
}

func (l *Logger) setOutputColor() {
	if outFile, okOut := l.out.(*os.File); okOut {
		if !isatty.IsTerminal(outFile.Fd()) {
			colorGreen = ""
			colorCyan = ""
			colorNoneOut = ""
			colorComponent = ""
		}
	}

	if errFile, okErr := l.err.(*os.File); okErr {
		if !isatty.IsTerminal(errFile.Fd()) {
			colorYellow = ""
			colorRed = ""
			colorNoneErr = ""
			colorComponent = ""
		}
	}
}

// SetOutput sets the output for stdout and stderr. If the output is not a terminal, color codes are disabled.
// WARNING: This is not thread safe and should be called before any logging is done.
func (l *Logger) SetOutput(out io.Writer, err io.Writer) {
	l.out = out
	l.err = err
	l.setOutputColor()
}

// NewSubLogger creates a new logger adding a component field with the same context and output as the parent logger
func (l *Logger) NewSubLogger(component string) *Logger {
	if l.component != nil {
		component = fmt.Sprintf("%s/%s", *l.component, component)
	}
	newLogger := &Logger{
		log:    l.log,
		ctx:    l.ctx,
		cancel: l.cancel,
	}
	newLogger.component = &component
	return newLogger
}

func (l *Logger) start() {
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		for {
			select {
			case <-l.ctx.Done():
				close(l.log)
				for log := range l.log {
					l.logMessage(log)
				}
				if outFile, okOut := l.out.(*os.File); okOut {
					outFile.Sync()
				}
				if errFile, okErr := l.err.(*os.File); okErr {
					errFile.Sync()
				}
				if l.file != nil {
					l.file.Sync()
				}
				return
			case log := <-l.log:
				l.logMessage(log)
			}
		}
	}()
}

// SetLevel sets the log level for the logger
func (l *Logger) SetLevel(level logLevel) {
	l.level = level
}

// ParseLevel parses a string log level and returns the corresponding logLevel
func (l *Logger) ParseLevel(level string) (logLevel, error) {
	switch strings.ToLower(level) {
	case "debug":
		return DEBUG, nil
	case "info":
		return INFO, nil
	case "warning":
		return WARNING, nil
	case "error":
		return ERROR, nil
	default:
		return defaultLogLevel, fmt.Errorf("not a valid fdlogger logLevel: %s", level)
	}

	var lvl logLevel
	return lvl, fmt.Errorf("not a valid fdlogger logLevel: %s", level)
}

// SetFileOutput sets the file output for the logger
func (l *Logger) SetFileOutput(file *os.File) {
	l.file = file
}

// Debug logs a debug message with optional fields
func (l *Logger) Debug(msg string, fields ...interface{}) string {
	if l.level > DEBUG {
		return ""
	}
	select {
	case <-l.ctx.Done():
		return ""
	case l.log <- &logMessage{
		component:   l.component,
		msg:         msg,
		logLevel:    DEBUG,
		extraFields: fields,
	}:
	}
	return ""
}

// Info logs an info message with optional fields
func (l *Logger) Info(msg string, fields ...interface{}) string {
	if l.level > INFO {
		return ""
	}
	select {
	case <-l.ctx.Done():
	case l.log <- &logMessage{
		component:   l.component,
		msg:         msg,
		logLevel:    INFO,
		extraFields: fields,
	}:
	}
	return ""
}

// Warn logs a warning message with optional fields
func (l *Logger) Warn(msg string, fields ...interface{}) string {
	if l.level > WARNING {
		return ""
	}
	select {
	case <-l.ctx.Done():
		return ""
	case l.log <- &logMessage{
		component:   l.component,
		msg:         msg,
		logLevel:    WARNING,
		extraFields: fields,
	}:
	}
	return ""
}

// Error logs an error message with optional fields
func (l *Logger) Error(msg string, fields ...interface{}) string {
	select {
	case <-l.ctx.Done():
		return ""
	case l.log <- &logMessage{
		component:   l.component,
		msg:         msg,
		logLevel:    ERROR,
		extraFields: fields,
	}:
	}
	return ""
}

// LogCallStack logs the current call stack with a message. Not implemented in this logger.
func (l *Logger) LogCallStack(msg string) {
	select {
	case <-l.ctx.Done():
		return
	case l.log <- &logMessage{
		component: l.component,
		msg:       fmt.Sprintf("LogCallStack not implemented - %s", msg),
		logLevel:  WARNING,
	}:
	}
}

// FileName returns the name of the log file, or an empty string if no file is set
func (l *Logger) FileName() string {
	if l.file == nil {
		return ""
	}
	return l.file.Name()
}

// Close gracefully shuts down the logger, ensuring all log messages are processed
func (l *Logger) Close() {
	if l.component != nil {
		l.Warn("Can't close a sub-logger")
		return
	}

	l.cancel()
	l.wg.Wait()
	if l.file != nil {
		l.file.Close()
	}
}

func (l *Logger) logMessage(msg *logMessage) {
	time := time.Now().Format("2006-01-02 15:04:05")
	var logLevel string
	var color string
	var colorNone string
	var out io.Writer
	switch msg.logLevel {
	case DEBUG:
		logLevel = "DEBUG"
		color = colorCyan
		colorNone = colorNoneOut
		out = l.out
	case INFO:
		logLevel = "INFO"
		color = colorGreen
		colorNone = colorNoneOut
		out = l.out
	case WARNING:
		logLevel = "WARNING"
		color = colorYellow
		colorNone = colorNoneErr
		out = l.err
	case ERROR:
		logLevel = "ERROR"
		color = colorRed
		colorNone = colorNoneErr
		out = l.err
	}
	componentString := ""
	if msg.component != nil {
		componentString = fmt.Sprintf("(%s%s%s)", colorComponent, *msg.component, colorNone)
	}
	fmt.Fprintf(out, "[%s]%s %s%s%s: %s\n", time, componentString, color, logLevel, colorNone, msg.msg)
	if l.file != nil {
		fmt.Fprintf(l.file, "[%s]%s %s: %s\n", time, componentString, logLevel, msg.msg)
	}
	if len(msg.extraFields) > 0 {
		logfields := make([]interface{}, 0, len(msg.extraFields))
		for _, field := range msg.extraFields {
			switch v := field.(type) {
			case error:
				logfields = append(logfields, map[string]interface{}{"error": v.Error()})
			case Fields, map[string]interface{}:
				newFields := make(map[string]interface{}, len(v))
				for key, val := range v {
					switch val := val.(type) {
					case error:
						newFields[key] = val.Error()
					default:
						newFields[key] = val
					}
				}
				logfields = append(logfields, newFields)
			default:
				logfields = append(logfields, field)
			}
		}
		data, err := yaml.Marshal(logfields)
		if err != nil {
			l.Warn("Failed to marshal extra fields to yaml")
		} else {
			fmt.Fprintf(out, "%s", string(data))
			if l.file != nil {
				fmt.Fprintf(l.file, "  %s\n", string(data))
			}
		}
	}
}
