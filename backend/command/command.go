// Package command 实现在服务器上直接执行的维护命令
package command

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gorm.io/gorm"

	"x-ui/backend/config"
	"x-ui/backend/model"
	"x-ui/backend/service"
)

// Usage 列出全部用法
const Usage = `用法:
  x-ui [-dir 配置目录]                                  启动面板
  x-ui reset-password [-dir 配置目录] [-username 用户名]   重置管理员密码
  x-ui disable-https [-dir 配置目录]                    关闭面板的 HTTPS

配置目录默认为 ` + config.DefaultDir + "\n"

var errOutdated = errors.New("数据库与当前版本不一致，请先启动一次面板")

// Runner 执行命令，结果写到 Out，错误写到 Err
type Runner struct {
	Out, Err io.Writer
}

// Run 执行 args 指定的命令，返回退出码：0 成功，1 执行失败，2 用法不正确
func (r *Runner) Run(args []string) int {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(r.Err)
	flags.Usage = func() { fmt.Fprint(r.Err, Usage) }
	dir := flags.String("dir", config.DefaultDir, "")

	var run func(db *gorm.DB) error
	switch args[0] {
	case "reset-password":
		username := flags.String("username", "", "")
		run = func(db *gorm.DB) error { return r.resetPassword(db, *username) }
	case "disable-https":
		run = r.disableHTTPS
	default:
		flags.Usage()
		return 2
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		flags.Usage()
		return 2
	}

	db, err := r.open(*dir)
	if err == nil {
		err = run(db)
	}
	if err != nil {
		fmt.Fprintln(r.Err, err)
		return 1
	}
	return 0
}

// open 打开已有面板的数据库。文件不存在时报错而不创建，否则目录写错时看起来像是成功了
func (r *Runner) open(dir string) (*gorm.DB, error) {
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); err != nil {
		return nil, fmt.Errorf("%s 不是面板的配置目录: %w", dir, err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	if cfg.DB.Type == config.SQLite {
		if _, err := os.Stat(cfg.DB.Path); err != nil {
			return nil, fmt.Errorf("数据库不存在: %w", err)
		}
	}
	db, err := cfg.DB.Open()
	if err != nil {
		return nil, fmt.Errorf("打开数据库: %w", err)
	}
	if m := db.Migrator(); !m.HasTable(&model.Setting{}) || !m.HasColumn(&model.User{}, "TrafficResetAt") {
		return nil, errOutdated
	}
	return db, nil
}

func (r *Runner) resetPassword(db *gorm.DB, username string) error {
	users, err := service.NewUserService(db, time.Now)
	if err != nil {
		return err
	}
	username, password, err := users.ResetPassword(username)
	if err != nil {
		return err
	}
	fmt.Fprintf(r.Out, "用户 %s 的新密码: %s（只显示这一次）\n", username, password)
	return nil
}

func (r *Runner) disableHTTPS(db *gorm.DB) error {
	settings := service.NewSettingService(db, service.NewWebCertificate(db, time.Now), time.Now)
	if err := settings.DisableHTTPS(); err != nil {
		return err
	}
	fmt.Fprintln(r.Out, "已关闭 HTTPS，面板在 1 分钟内生效，之后用 http:// 访问")
	return nil
}
