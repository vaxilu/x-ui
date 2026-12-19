package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	gomysql "github.com/go-sql-driver/mysql"
	"gopkg.in/ini.v1"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	DefaultDir = "/etc/x-ui"
	FileName   = "x-ui.conf"
)

// defaultConf 既是首次启动时写出的配置文件内容，也是加载时的默认值来源
const defaultConf = `[web]
# 监听地址
listen = :54321

[database]
# sqlite 或 mysql
type = sqlite
# sqlite 数据库文件路径，相对路径基于配置目录
path = x-ui.db
# 以下为 mysql 连接信息
host = 127.0.0.1
port = 3306
user = root
password =
name = xui

[acme]
# 自动申请证书使用的 ACME 目录地址，默认为 Let's Encrypt
directory = https://acme-v02.api.letsencrypt.org/directory
`

var errLegacyDB = errors.New("这是旧版 x-ui（0.3.x）的数据库，与新版不兼容，不能直接升级；请备份后移走该文件，或改用其他数据库")

type Config struct {
	// Dir 是配置目录，面板使用和保存的文件都放在这里
	Dir  string   `ini:"-"`
	Web  Web      `ini:"web"`
	DB   Database `ini:"database"`
	ACME ACME     `ini:"acme"`
}

type ACME struct {
	Directory string `ini:"directory"`
}

type Web struct {
	Listen string `ini:"listen"`
}

type DBType string

const (
	SQLite DBType = "sqlite"
	MySQL  DBType = "mysql"
)

type Database struct {
	Type     DBType `ini:"type"`
	Path     string `ini:"path"`
	Host     string `ini:"host"`
	Port     int    `ini:"port"`
	User     string `ini:"user"`
	Password string `ini:"password"`
	Name     string `ini:"name"`
}

// Load 读取 dir 下的 x-ui.conf；目录或文件不存在时创建并写入默认配置
func Load(dir string) (Config, error) {
	c := Config{Dir: dir}
	path := filepath.Join(dir, FileName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return c, err
	}
	// O_EXCL 保证不会覆盖已有的配置文件；0600 是因为文件里可能有 mysql 密码
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case err == nil:
		_, err = f.WriteString(defaultConf)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return c, fmt.Errorf("写入默认配置 %s: %w", path, err)
		}
	case !errors.Is(err, fs.ErrExist):
		return c, err
	}

	return parse(dir, path)
}

// parse 解析配置，source 是文件路径或 []byte 形式的内容，没有写的项取默认值
func parse(dir string, source any) (Config, error) {
	c := Config{Dir: dir}
	path := filepath.Join(dir, FileName)
	// 只认整行注释，mysql 密码里可能有 # 或 ;
	file, err := ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: true}, []byte(defaultConf), source)
	if err != nil {
		return c, fmt.Errorf("解析 %s: %w", path, err)
	}
	if err := file.StrictMapTo(&c); err != nil {
		return c, fmt.Errorf("解析 %s: %w", path, err)
	}

	if c.Web.Listen == "" {
		return c, fmt.Errorf("%s: web.listen 不能为空", path)
	}
	if u, err := url.Parse(c.ACME.Directory); err != nil || u.Scheme != "https" || u.Host == "" {
		return c, fmt.Errorf("%s: acme.directory 应为 https 网址", path)
	}

	switch c.DB.Type {
	case SQLite:
		if c.DB.Path == "" {
			return c, fmt.Errorf("%s: database.path 不能为空", path)
		}
		if !filepath.IsAbs(c.DB.Path) {
			c.DB.Path = filepath.Join(dir, c.DB.Path)
		}
	case MySQL:
		if c.DB.Host == "" || c.DB.User == "" || c.DB.Name == "" {
			return c, fmt.Errorf("%s: database.type = mysql 时必须填写 database.host、user、name", path)
		}
		if c.DB.Port <= 0 || c.DB.Port > 65535 {
			return c, fmt.Errorf("%s: database.port 应为 1-65535", path)
		}
	default:
		return c, fmt.Errorf("%s: 不支持的数据库类型 %q", path, c.DB.Type)
	}
	return c, nil
}

// SetListen 修改配置文件中的监听地址，保留注释和其他内容
func (c Config) SetListen(listen string) error {
	path, err := filepath.EvalSymlinks(filepath.Join(c.Dir, FileName))
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	edited := replaceListen(string(old), listen)
	want := c
	want.Web.Listen = listen
	// 按行修改识别不了 ini 的全部写法，写入前确认只有监听地址变了
	if got, err := parse(c.Dir, []byte(edited)); err != nil || got != want {
		return fmt.Errorf("无法自动修改 %s，请手动修改 web.listen", path)
	}

	// 先写临时文件再改名，中途失败不会损坏配置；CreateTemp 创建的文件权限是 0600
	f, err := os.CreateTemp(filepath.Dir(path), FileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(edited)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func replaceListen(conf, listen string) string {
	setting := "listen = " + listen
	lines := strings.Split(conf, "\n")
	section, web, found := "", -1, false
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if section == "web" {
				web = i
			}
			continue
		}
		if key, _, ok := strings.Cut(line, "="); ok && section == "web" && strings.TrimSpace(key) == "listen" {
			lines[i], found = setting, true
		}
	}
	switch {
	case found:
	case web >= 0:
		lines = slices.Insert(lines, web+1, setting)
	default:
		lines = append(lines, "[web]", setting, "")
	}
	return strings.Join(lines, "\n")
}

// BackupSQLite 把正在使用的 sqlite 数据库完整复制到 dest，dest 不能已存在
func (d Database) BackupSQLite(db *gorm.DB, dest string) error {
	return db.Exec("VACUUM INTO ?", dest).Error
}

// mysqlDSN 由驱动负责拼接和转义，密码里的 @ : / 等字符不会破坏 DSN
func (d Database) mysqlDSN() string {
	c := gomysql.NewConfig()
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
	c.User = d.User
	c.Passwd = d.Password
	c.DBName = d.Name
	c.ParseTime = true
	c.Loc = time.Local
	c.Params = map[string]string{"charset": "utf8mb4"}
	return c.FormatDSN()
}

// String 返回用于显示的说明，不含密码
func (d Database) String() string {
	if d.Type == MySQL {
		return fmt.Sprintf("mysql，%s/%s", net.JoinHostPort(d.Host, strconv.Itoa(d.Port)), d.Name)
	}
	return "sqlite，" + d.Path
}

func (d Database) Open() (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch d.Type {
	case SQLite:
		// 等锁而不是立即报「database is locked」；事务一开始就取写锁，先读后写的事务才不会在升级锁时失败
		dialector = sqlite.Open(d.Path + "?_pragma=busy_timeout(5000)&_txlock=immediate")
	case MySQL:
		dialector = mysql.Open(d.mysqlDSN())
	default:
		return nil, fmt.Errorf("不支持的数据库类型: %q", d.Type)
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		// 不记录「查无记录」，SQL 只打印占位符：用户输入（可能是误填的密码）不进日志
		Logger: logger.New(log.New(os.Stderr, "\n", log.LstdFlags), logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
		}),
	})
	if err != nil {
		return nil, err
	}
	// 0.3.x 默认使用同一个数据库文件，表名相同但结构不兼容，必须在迁移前拦住；stream_settings 列只有旧版才有
	if db.Migrator().HasColumn("inbounds", "stream_settings") {
		return nil, errLegacyDB
	}
	return db, nil
}
