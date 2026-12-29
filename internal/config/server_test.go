package config

import (
	"bytes"
	"flag"
	"io"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultServer(t *testing.T) {
	assert.Equal(t, Server{
		Address:         "localhost:8080",
		StoreInterval:   300 * time.Second,
		FileStoragePath: "metrics-db.json",
		Restore:         false,
		AuditFileMode:   0o600,
		LogLevel:        "info",
	}, DefaultServer())
}

func TestLoadServerDefaults(t *testing.T) {
	cfg, err := LoadServer(nil, nil, io.Discard)

	require.NoError(t, err)
	assert.Equal(t, "localhost:8080", cfg.Address)
	assert.Equal(t, DefaultServer(), cfg)
}

func TestLoadServerAddress(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"через знак равенства", []string{"-a=example:9090"}, "example:9090"},
		{"через пробел", []string{"-a", "example:9090"}, "example:9090"},
		{"только порт", []string{"-a=:9090"}, ":9090"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, nil, io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Address)
		})
	}
}

func TestLoadServerErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"неизвестный флаг", []string{"-x=1"}},
		{"неизвестный флаг без значения", []string{"-unknown"}},
		{"флаг агента серверу не подходит", []string{"-p=2"}},
		{"лишний позиционный аргумент", []string{"-a=example:9090", "мусор"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadServer(tt.args, nil, io.Discard)

			assert.Error(t, err)
		})
	}
}

func TestLoadServerHelp(t *testing.T) {
	_, err := LoadServer([]string{"-h"}, nil, io.Discard)

	assert.ErrorIs(t, err, flag.ErrHelp)
}

func TestLoadServerEnv(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"только env", nil, map[string]string{"ADDRESS": "env:1"}, "env:1"},
		{"env приоритетнее флага", []string{"-a=flag:2"}, map[string]string{"ADDRESS": "env:1"}, "env:1"},
		{"флаг, если env не задан", []string{"-a=flag:2"}, map[string]string{}, "flag:2"},
		{"пустой ADDRESS игнорируется", []string{"-a=flag:2"}, map[string]string{"ADDRESS": ""}, "flag:2"},
		{"по умолчанию без env и флага", nil, map[string]string{}, "localhost:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Address)
		})
	}
}

func TestLoadServerHelpListsEnv(t *testing.T) {
	var out bytes.Buffer

	_, err := LoadServer([]string{"-h"}, nil, &out)

	require.ErrorIs(t, err, flag.ErrHelp)
	assert.Contains(t, out.String(), "Usage of server:")
	assert.Contains(t, out.String(), "-a string")
	assert.Contains(t, out.String(), "ADDRESS")
	assert.NotContains(t, out.String(), "REPORT_INTERVAL")

	for _, want := range []string{"-i секунды", "-f путь", "-r\t", "-d строка", "STORE_INTERVAL", "FILE_STORAGE_PATH", "RESTORE", "DATABASE_DSN", "-audit-file-mode права", "(default 0600)", "AUDIT_FILE_MODE", "-log-level уровень", "(default info)", "LOG_LEVEL"} {
		assert.Contains(t, out.String(), want)
	}
}

func TestLoadServerStorageFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want Server
	}{
		{
			name: "флаги",
			args: []string{"-i=10", "-f=/tmp/x.json", "-r"},
			want: Server{Address: DefaultAddress, StoreInterval: 10 * time.Second, FileStoragePath: "/tmp/x.json", Restore: true},
		},
		{
			name: "флаги через пробел",
			args: []string{"-i", "0", "-f", "x.json", "-r=false"},
			want: Server{Address: DefaultAddress, StoreInterval: 0, FileStoragePath: "x.json", Restore: false},
		},
		{
			name: "пустой путь флагом отключает файл",
			args: []string{"-f="},
			want: Server{Address: DefaultAddress, StoreInterval: DefaultStoreInterval, FileStoragePath: "", Restore: false},
		},
		{
			name: "только env",
			env:  map[string]string{"STORE_INTERVAL": "0", "FILE_STORAGE_PATH": "/env.json", "RESTORE": "true"},
			want: Server{Address: DefaultAddress, StoreInterval: 0, FileStoragePath: "/env.json", Restore: true},
		},
		{
			name: "env приоритетнее флагов",
			args: []string{"-i=10", "-f=/flag.json", "-r=true"},
			env:  map[string]string{"STORE_INTERVAL": "2", "FILE_STORAGE_PATH": "/env.json", "RESTORE": "false"},
			want: Server{Address: DefaultAddress, StoreInterval: 2 * time.Second, FileStoragePath: "/env.json", Restore: false},
		},
		{
			name: "пустые env игнорируются",
			args: []string{"-i=10", "-f=/flag.json", "-r"},
			env:  map[string]string{"STORE_INTERVAL": "", "FILE_STORAGE_PATH": "", "RESTORE": ""},
			want: Server{Address: DefaultAddress, StoreInterval: 10 * time.Second, FileStoragePath: "/flag.json", Restore: true},
		},
		{
			name: "по умолчанию",
			env:  map[string]string{},
			want: DefaultServer(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			tt.want.AuditFileMode = DefaultAuditFileMode
			tt.want.LogLevel = DefaultLogLevel
			assert.Equal(t, tt.want, cfg)
		})
	}
}

func TestLoadServerDatabaseDSN(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"флаг", []string{"-d=postgres://flag/db"}, nil, "postgres://flag/db"},
		{"флаг через пробел", []string{"-d", "postgres://flag/db"}, nil, "postgres://flag/db"},
		{"только env", nil, map[string]string{"DATABASE_DSN": "postgres://env/db"}, "postgres://env/db"},
		{"env приоритетнее флага", []string{"-d=postgres://flag/db"}, map[string]string{"DATABASE_DSN": "postgres://env/db"}, "postgres://env/db"},
		{"пустой env игнорируется", []string{"-d=postgres://flag/db"}, map[string]string{"DATABASE_DSN": ""}, "postgres://flag/db"},
		{"по умолчанию пусто", nil, map[string]string{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.DatabaseDSN)
		})
	}
}

func TestLoadServerKey(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"флаг", []string{"-k=flag-key"}, nil, "flag-key"},
		{"только env", nil, map[string]string{"KEY": "env-key"}, "env-key"},
		{"env приоритетнее флага", []string{"-k=flag-key"}, map[string]string{"KEY": "env-key"}, "env-key"},
		{"по умолчанию пусто", nil, map[string]string{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Key)
		})
	}
}

func TestLoadServerStorageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"отрицательный интервал", []string{"-i=-1"}, nil},
		{"интервал не число", []string{"-i=abc"}, nil},
		{"интервал с единицами", []string{"-i=10s"}, nil},
		{"env интервал не число", nil, map[string]string{"STORE_INTERVAL": "abc"}},
		{"флаг restore не bool", []string{"-r=abc"}, nil},
		{"env restore не bool", nil, map[string]string{"RESTORE": "abc"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			assert.Error(t, err)
		})
	}
}

func TestLoadServerAudit(t *testing.T) {
	const (
		file1 = "one.log"
		file2 = "two.log"
		url1  = "http://one:9090/audit"
		url2  = "https://two/audit"
	)

	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		wantFile string
		wantURL  string
	}{
		{"флаги", []string{"--audit-file=" + file1, "--audit-url=" + url1}, nil, file1, url1},
		{"флаги через пробел", []string{"--audit-file", file1, "--audit-url", url1}, nil, file1, url1},
		{"только env", nil, map[string]string{"AUDIT_FILE": file2, "AUDIT_URL": url2}, file2, url2},
		{
			"env приоритетнее флагов",
			[]string{"--audit-file=" + file1, "--audit-url=" + url1},
			map[string]string{"AUDIT_FILE": file2, "AUDIT_URL": url2},
			file2, url2,
		},
		{"только файл", []string{"--audit-file=" + file1}, nil, file1, ""},
		{"только URL", []string{"--audit-url=" + url1}, nil, "", url1},
		{"пустые значения", []string{"--audit-file=", "--audit-url="}, map[string]string{"AUDIT_FILE": "", "AUDIT_URL": ""}, "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.wantFile, cfg.AuditFile)
			assert.Equal(t, tt.wantURL, cfg.AuditURL)
		})
	}
}

func TestLoadServerAuditFileMode(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want os.FileMode
	}{
		{"по умолчанию", nil, nil, 0o600},
		{"флаг", []string{"--audit-file-mode=0640"}, nil, 0o640},
		{"без ведущего нуля", []string{"--audit-file-mode", "644"}, nil, 0o644},
		{"только env", nil, map[string]string{"AUDIT_FILE_MODE": "0660"}, 0o660},
		{"env приоритетнее флага", []string{"--audit-file-mode=0640"}, map[string]string{"AUDIT_FILE_MODE": "0600"}, 0o600},
		{"пустой env игнорируется", []string{"--audit-file-mode=0640"}, map[string]string{"AUDIT_FILE_MODE": ""}, 0o640},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.AuditFileMode)
		})
	}
}

func TestLoadServerAuditFileModeErrors(t *testing.T) {
	for name, value := range map[string]string{
		"не число":                 "rw-------",
		"не восьмеричное":          "0680",
		"отрицательное":            "-600",
		"слишком большое":          "77777777777777777777777",
		"ноль":                     "0",
		"владелец не может писать": "0440",
		"владелец не может читать": "0200",
		"право на исполнение":      "0700",
		"специальные биты":         "4600",
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer

			_, err := LoadServer([]string{"--audit-file-mode=" + value}, nil, &out)
			require.Error(t, err)
			assert.Contains(t, out.String(), errNotFileMode.Error())

			_, err = LoadServer(nil, envMap(map[string]string{"AUDIT_FILE_MODE": value}), io.Discard)
			assert.ErrorIs(t, err, errNotFileMode)
		})
	}
}

func TestLoadServerAuditURLErrors(t *testing.T) {
	for _, value := range []string{"localhost:9090", "/audit", "ftp://host/audit", "http://", "http://:9090/audit", "http://host:port/"} {
		t.Run(value, func(t *testing.T) {
			for source, load := range map[string]func(io.Writer) error{
				"флаг": func(out io.Writer) error {
					_, err := LoadServer([]string{"--audit-url=" + value}, nil, out)
					return err
				},
				"env": func(out io.Writer) error {
					_, err := LoadServer(nil, envMap(map[string]string{"AUDIT_URL": value}), out)
					return err
				},
			} {
				var out bytes.Buffer
				err := load(&out)

				require.ErrorIs(t, err, errNotHTTPURL, source)
				assert.Equal(t, err.Error()+"\n", out.String(), source)
			}
		})
	}
}

func TestLoadServerAuditURLErrorHidesValue(t *testing.T) {
	const value = "htp://host/audit?id=hidden-part"

	var out bytes.Buffer
	_, err := LoadServer([]string{"--audit-url=" + value}, nil, &out)
	require.Error(t, err)
	_, err = LoadServer(nil, envMap(map[string]string{"AUDIT_URL": value}), &out)
	require.Error(t, err)

	assert.NotContains(t, out.String(), "hidden-part", "в URL может быть токен")
}

func TestLoadServerLogLevel(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"по умолчанию", nil, nil, "info"},
		{"флаг", []string{"--log-level=debug"}, nil, "debug"},
		{"только env", nil, map[string]string{"LOG_LEVEL": "warn"}, "warn"},
		{"регистр не важен", nil, map[string]string{"LOG_LEVEL": "DEBUG"}, "debug"},
		{"env приоритетнее флага", []string{"--log-level", "debug"}, map[string]string{"LOG_LEVEL": "error"}, "error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.LogLevel)
		})
	}
}

func TestLoadServerLogLevelErrors(t *testing.T) {
	for _, value := range []string{"verbose", "fatal", "0"} {
		t.Run(value, func(t *testing.T) {
			var out bytes.Buffer

			_, err := LoadServer([]string{"--log-level=" + value}, nil, &out)
			require.Error(t, err)
			assert.Contains(t, out.String(), errNotLogLevel.Error())

			_, err = LoadServer(nil, envMap(map[string]string{"LOG_LEVEL": value}), io.Discard)
			assert.ErrorIs(t, err, errNotLogLevel)
		})
	}
}

func TestLoadServerPprofAddress(t *testing.T) {
	const (
		addr1 = "localhost:6060"
		addr2 = "localhost:7070"
	)

	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"по умолчанию выключен", nil, nil, ""},
		{"флаг", []string{"--pprof-address=" + addr1}, nil, addr1},
		{"только env", nil, map[string]string{"PPROF_ADDRESS": addr2}, addr2},
		{"env приоритетнее флага", []string{"--pprof-address", addr1}, map[string]string{"PPROF_ADDRESS": addr2}, addr2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadServer(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.PprofAddress)
		})
	}
}
