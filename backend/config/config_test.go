package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gomysql "github.com/go-sql-driver/mysql"
)

func writeConf(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadCreatesDefault(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x-ui")
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Web.Listen != ":54321" || c.DB.Type != SQLite || c.DB.Path != filepath.Join(dir, "x-ui.db") {
		t.Fatalf("默认配置不对: %+v", c)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("配置文件权限应为 0600，实际 %v", info.Mode().Perm())
	}

	// 已有文件不会被默认配置覆盖
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("[web]\nlisten = :1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(dir); err != nil || c.Web.Listen != ":1" {
		t.Fatalf("listen=%q err=%v", c.Web.Listen, err)
	}
}

// 仓库根目录的 x-ui.conf 是对外提供的默认配置，须与代码内置的默认值保持一致
func TestRepoDefaultConfMatches(t *testing.T) {
	b, err := os.ReadFile("../../x-ui.conf")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != defaultConf {
		t.Fatal("仓库根目录的 x-ui.conf 与 config.defaultConf 不一致，修改其中一个时要同步另一个")
	}
}

func TestLoadPartialFileKeepsDefaults(t *testing.T) {
	dir := writeConf(t, "[web]\nlisten = :1\n")
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Web.Listen != ":1" || c.DB.Type != SQLite || c.DB.Path != filepath.Join(dir, "x-ui.db") {
		t.Fatalf("未填写的项应取默认值: %+v", c)
	}
}

func TestLoadSQLitePath(t *testing.T) {
	dir := writeConf(t, "[database]\npath = /var/lib/x-ui/panel.db\n")
	if c, err := Load(dir); err != nil || c.DB.Path != "/var/lib/x-ui/panel.db" {
		t.Fatalf("绝对路径应原样保留: path=%q err=%v", c.DB.Path, err)
	}
	dir = writeConf(t, "[database]\npath = data/panel.db\n")
	if c, err := Load(dir); err != nil || c.DB.Path != filepath.Join(dir, "data/panel.db") {
		t.Fatalf("相对路径应基于配置目录: path=%q err=%v", c.DB.Path, err)
	}
}

func TestLoadMySQLPasswordSpecialChars(t *testing.T) {
	pass := "p#a;ss@w:o/rd)"
	dir := writeConf(t, "[database]\ntype = mysql\nhost = db.local\nport = 3307\nuser = u\npassword = "+pass+"\nname = xui\n")
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Password != pass {
		t.Fatalf("password 被截断或改写: %q", c.DB.Password)
	}
	got, err := gomysql.ParseDSN(c.DB.mysqlDSN())
	if err != nil {
		t.Fatal(err)
	}
	if got.Passwd != pass || got.Addr != "db.local:3307" || got.User != "u" || got.DBName != "xui" || !got.ParseTime {
		t.Fatalf("拼出的 DSN 解析结果不对: %+v", got)
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := map[string]string{
		"mysql 无 host":  "[database]\ntype = mysql\nhost =\n",
		"mysql 端口越界":    "[database]\ntype = mysql\nport = 70000\n",
		"sqlite 无 path": "[database]\npath =\n",
		"未知数据库类型":       "[database]\ntype = pg\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConf(t, content))
			if err == nil || !strings.Contains(err.Error(), FileName) {
				t.Fatalf("应返回带文件路径的错误，得到 %v", err)
			}
		})
	}
}

func TestOpenRejectsLegacyDatabase(t *testing.T) {
	d := Database{Type: SQLite, Path: filepath.Join(t.TempDir(), "x-ui.db")}
	db, err := d.Open()
	if err != nil {
		t.Fatalf("空数据库应能打开: %v", err)
	}
	if err := db.Exec("CREATE TABLE inbounds (id integer PRIMARY KEY, stream_settings text)").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(); !errors.Is(err, errLegacyDB) {
		t.Fatalf("应拒绝旧版数据库，实际 %v", err)
	}
}

func TestSetListen(t *testing.T) {
	for name, c := range map[string]struct{ conf, want string }{
		"保留注释和其他内容": {
			"# 说明\n[web]\n# listen = :1\nlisten=127.0.0.1:1\n\n[database]\ntype = mysql\npassword = a#b;c=d\n",
			"# 说明\n[web]\n# listen = :1\nlisten = :2\n\n[database]\ntype = mysql\npassword = a#b;c=d\n",
		},
		"没有写监听地址":  {"[web]\n[acme]\n", "[web]\nlisten = :2\n[acme]\n"},
		"没有 web 段": {"[database]\ntype = sqlite", "[database]\ntype = sqlite\n[web]\nlisten = :2\n"},
		"空文件":      {"", "\n[web]\nlisten = :2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeConf(t, c.conf)
			cfg, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.SetListen(":2"); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, FileName))
			if err != nil || string(got) != c.want {
				t.Fatalf("%q %v", got, err)
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Errorf("留下了临时文件: %v", left)
			}
		})
	}

	// 按行修改识别不了的写法不改动文件
	const odd = "[web]\nlisten : :1\n"
	dir := writeConf(t, odd)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.SetListen(":2")
	got, _ := os.ReadFile(filepath.Join(dir, FileName))
	if err == nil || string(got) != odd {
		t.Fatalf("%q %v", got, err)
	}
}
