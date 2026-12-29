// Package config загружает настройки сервера и агента из флагов и переменных
// окружения. Переменная окружения приоритетнее флага, флаг — значения по умолчанию.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	// DefaultAddress — адрес сервера по умолчанию.
	DefaultAddress    = "localhost:8080"
	addressUsage      = "адрес эндпоинта HTTP-сервера"
	envAddress        = "ADDRESS"
	envReportInterval = "REPORT_INTERVAL"
	envPollInterval   = "POLL_INTERVAL"
	envKey            = "KEY"
	envRateLimit      = "RATE_LIMIT"
	keyUsage          = "`ключ` для подписи данных HMAC-SHA256 (пусто — без подписи)"
)

// LookupEnv ищет переменную окружения по имени. Обычно это os.LookupEnv.
type LookupEnv func(key string) (string, bool)

type flagSet struct {
	*flag.FlagSet
	envs []envVar
}

type envVar struct {
	name string
	flag *flag.Flag
}

func newFlagSet(name string, errOut io.Writer) *flagSet {
	fs := &flagSet{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError)}
	fs.SetOutput(errOut)
	fs.Usage = fs.usage

	return fs
}

func (fs *flagSet) stringVar(dst *string, name, env, usage string) {
	fs.StringVar(dst, name, *dst, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) secondsVar(dst *time.Duration, name, env, usage string) {
	fs.Var((*secondsValue)(dst), name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) nonNegativeSecondsVar(dst *time.Duration, name, env, usage string) {
	fs.Var((*nonNegativeSecondsValue)(dst), name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) boundedIntVar(dst *int, name, env, usage string, limit int) {
	fs.Var(&boundedIntValue{dst: dst, limit: limit}, name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) boolVar(dst *bool, name, env, usage string) {
	fs.BoolVar(dst, name, *dst, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) logLevelVar(dst *string, name, env, usage string) {
	fs.Var((*logLevelValue)(dst), name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) fileModeVar(dst *os.FileMode, name, env, usage string) {
	fs.Var((*fileModeValue)(dst), name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) bindEnv(env, flagName string) {
	f := fs.Lookup(flagName)
	if f == nil {
		panic(fmt.Sprintf("config: переменная %s привязана к незарегистрированному флагу -%s", env, flagName))
	}

	fs.envs = append(fs.envs, envVar{name: env, flag: f})
}

func (fs *flagSet) usage() {
	out := fs.Output()

	fmt.Fprintf(out, "Usage of %s:\n", fs.Name())
	fs.PrintDefaults()

	if len(fs.envs) == 0 {
		return
	}

	fmt.Fprintln(out, "\nПеременные окружения (приоритетнее флагов):")

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, e := range fs.envs {
		_, usage := flag.UnquoteUsage(e.flag)
		fmt.Fprintf(w, "  %s\t%s (-%s)\n", e.name, usage, e.flag.Name)
	}

	w.Flush()
}

func (fs *flagSet) parse(args []string, lookup LookupEnv) error {
	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() > 0 {
		err := fmt.Errorf("неизвестный аргумент: %q", fs.Arg(0))
		fmt.Fprintln(fs.Output(), err)
		fs.Usage()

		return err
	}

	return fs.applyEnv(lookup)
}

func (fs *flagSet) applyEnv(lookup LookupEnv) error {
	if lookup == nil {
		return nil
	}

	for _, e := range fs.envs {
		v, ok := lookup(e.name)
		if !ok || v == "" {
			continue
		}

		if err := fs.Set(e.flag.Name, v); err != nil {
			err = fmt.Errorf("некорректное значение %s=%q: %w", e.name, v, err)
			fmt.Fprintln(fs.Output(), err)

			return err
		}
	}

	return nil
}

// ExitCode возвращает код завершения программы для ошибки загрузки настроек: 0, если
// ошибки нет или запрошена справка, иначе 2.
func ExitCode(err error) int {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}

	return 2
}

type secondsValue time.Duration

func (v *secondsValue) String() string {
	return strconv.Itoa(int(time.Duration(*v).Seconds()))
}

const maxSeconds = int64(math.MaxInt64 / int64(time.Second))

var (
	errNotInt         = errors.New("ожидается целое число")
	errNotSeconds     = errors.New("ожидается целое число секунд")
	errNotPositive    = errors.New("должно быть больше нуля")
	errNegative       = errors.New("не должно быть отрицательным")
	errTooLarge       = errors.New("должно быть не больше")
	errTooManySeconds = fmt.Errorf("должно быть не больше %d", maxSeconds)
	errNotHTTPURL     = errors.New("ожидается полный URL вида http://host/path или https://host/path")
	errNotLogLevel    = errors.New("ожидается debug, info, warn или error")
	errNotFileMode    = errors.New("ожидаются восьмеричные права от 0600 до 0666 без права на исполнение, например 0640")
)

func (v *secondsValue) Set(s string) error {
	d, err := parseSeconds(s)
	if errors.Is(err, errNegative) {
		return errNotPositive
	}

	if err != nil {
		return err
	}

	if d == 0 {
		return errNotPositive
	}

	*v = secondsValue(d)

	return nil
}

// nonNegativeSecondsValue — как secondsValue, но допускает 0.
type nonNegativeSecondsValue time.Duration

func (v *nonNegativeSecondsValue) String() string {
	return (*secondsValue)(v).String()
}

func (v *nonNegativeSecondsValue) Set(s string) error {
	d, err := parseSeconds(s)
	if err != nil {
		return err
	}

	*v = nonNegativeSecondsValue(d)

	return nil
}

func parseSeconds(s string) (time.Duration, error) {
	seconds, err := strconv.ParseInt(s, 10, 64)
	switch {
	case errors.Is(err, strconv.ErrRange):
		if strings.HasPrefix(s, "-") {
			return 0, errNegative
		}

		return 0, errTooManySeconds
	case err != nil:
		return 0, errNotSeconds
	}

	if seconds < 0 {
		return 0, errNegative
	}

	if seconds > maxSeconds {
		return 0, errTooManySeconds
	}

	return time.Duration(seconds) * time.Second, nil
}

type boundedIntValue struct {
	dst   *int
	limit int
}

func (v *boundedIntValue) String() string {
	if v.dst == nil {
		return "0"
	}

	return strconv.Itoa(*v.dst)
}

func (v *boundedIntValue) Set(s string) error {
	n, err := strconv.Atoi(s)
	switch {
	case errors.Is(err, strconv.ErrRange):
		if strings.HasPrefix(s, "-") {
			return errNotPositive
		}

		return v.errTooLarge()
	case err != nil:
		return errNotInt
	}

	if n <= 0 {
		return errNotPositive
	}

	if n > v.limit {
		return v.errTooLarge()
	}

	*v.dst = n

	return nil
}

func (v *boundedIntValue) errTooLarge() error {
	return fmt.Errorf("%w %d", errTooLarge, v.limit)
}

// fileModeValue — права создаваемого файла. Владельцу нужны чтение и запись, иначе
// сервер не откроет свой же файл после перезапуска.
type fileModeValue os.FileMode

func (v *fileModeValue) String() string {
	return fmt.Sprintf("%04o", uint32(*v))
}

func (v *fileModeValue) Set(s string) error {
	mode, err := strconv.ParseUint(s, 8, 32)
	if err != nil || mode&0o600 != 0o600 || mode&^0o666 != 0 {
		return errNotFileMode
	}

	*v = fileModeValue(mode)

	return nil
}

type logLevelValue string

func (v *logLevelValue) String() string {
	return string(*v)
}

func (v *logLevelValue) Set(s string) error {
	switch level := strings.ToLower(s); level {
	case "debug", "info", "warn", "error":
		*v = logLevelValue(level)
		return nil
	default:
		return errNotLogLevel
	}
}

func validateHTTPURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errNotHTTPURL
	}

	return nil
}
