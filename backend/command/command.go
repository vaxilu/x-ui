// Package command 实现在服务器上直接执行的维护命令
package command

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"x-ui/backend/config"
	"x-ui/backend/model"
	"x-ui/backend/service"
)

// Usage 列出全部用法
const Usage = `用法:
  x-ui status                 查看运行状态和配置
  x-ui start                  启动面板
  x-ui stop                   停止面板
  x-ui restart                重启面板
  x-ui log                    持续查看日志，按 Ctrl+C 退出
  x-ui update [版本]          更新到最新版或指定版本
  x-ui uninstall              卸载面板，保留配置和数据

  x-ui set-port <端口>        修改面板端口并重启
  x-ui reset-password         重置管理员密码，随机生成新密码
      -input                  自己输入新密码
      -username <用户名>      有多个管理员时指定其中一个
  x-ui disable-https          关闭面板的 HTTPS
  x-ui backup [文件]          备份配置和 SQLite 数据库

  x-ui run                    在前台运行面板，由系统服务使用

run、status、set-port、reset-password、disable-https、backup 可以用 -dir <目录> 指定配置目录，
写在其他参数前面，默认为 ` + config.DefaultDir + "\n"

var errOutdated = errors.New("数据库与当前版本不一致，请先启动一次面板")

// Runner 执行命令，从 In 读取用户输入，结果写到 Out，错误写到 Err
type Runner struct {
	In       io.Reader
	Out, Err io.Writer
	// 面板的版本号
	Version string
}

// Run 执行 args 指定的命令，返回退出码：0 成功，1 执行失败，2 用法不正确
func (r *Runner) Run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(r.Out, Usage)
		return 0
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(r.Err)
	flags.Usage = func() { fmt.Fprint(r.Err, Usage) }
	dir := config.DefaultDir
	withDir := func() { flags.StringVar(&dir, "dir", dir, "") }

	// 命令之后除选项外最少和最多的参数个数
	minArgs, maxArgs := 0, 0
	var run func() error
	switch args[0] {
	case "help", "-h", "-help", "--help":
		fmt.Fprint(r.Out, Usage)
		return 0
	case "status":
		withDir()
		run = func() error { return r.status(dir) }
	case "start", "stop", "restart":
		run = func() error { return r.control(args[0]) }
	case "log":
		run = func() error { return r.exec("journalctl", "-u", unit, "-n", "100", "-f") }
	case "update":
		maxArgs = 1
		run = func() error { return r.update(flags.Arg(0)) }
	case "uninstall":
		run = r.uninstall
	case "set-port":
		withDir()
		minArgs, maxArgs = 1, 1
		run = func() error { return r.setPort(dir, flags.Arg(0)) }
	case "reset-password":
		withDir()
		username := flags.String("username", "", "")
		input := flags.Bool("input", false, "")
		run = func() error { return r.resetPassword(dir, *username, *input) }
	case "disable-https":
		withDir()
		run = func() error { return r.disableHTTPS(dir) }
	case "backup":
		withDir()
		maxArgs = 1
		run = func() error { return r.backup(dir, flags.Arg(0)) }
	default:
		flags.Usage()
		return 2
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() < minArgs || flags.NArg() > maxArgs {
		flags.Usage()
		return 2
	}
	if err := run(); err != nil {
		fmt.Fprintln(r.Err, err)
		return 1
	}
	return 0
}

// load 读取已有面板的配置。文件不存在时报错而不创建，否则目录写错时看起来像是成功了
func (r *Runner) load(dir string) (config.Config, error) {
	if _, err := os.Stat(filepath.Join(dir, config.FileName)); errors.Is(err, fs.ErrPermission) {
		return config.Config{}, fmt.Errorf("没有权限读取 %s，请使用 root 用户运行", dir)
	} else if err != nil {
		return config.Config{}, fmt.Errorf("%s 不是面板的配置目录: %w", dir, err)
	}
	return config.Load(dir)
}

// open 打开已有面板的数据库，文件不存在时报错而不创建
func (r *Runner) open(cfg config.Config) (*gorm.DB, error) {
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

func (r *Runner) loadAndOpen(dir string) (*gorm.DB, error) {
	cfg, err := r.load(dir)
	if err != nil {
		return nil, err
	}
	return r.open(cfg)
}

func (r *Runner) resetPassword(dir, username string, input bool) error {
	db, err := r.loadAndOpen(dir)
	if err != nil {
		return err
	}
	users, err := service.NewUserService(db, time.Now)
	if err != nil {
		return err
	}
	var password string
	if input {
		if password, err = r.readPassword(); err != nil {
			return err
		}
	}
	username, password, err = users.ResetPassword(username, password)
	if err != nil {
		return err
	}
	if input {
		fmt.Fprintf(r.Out, "已修改用户 %s 的密码\n", username)
		return nil
	}
	fmt.Fprintf(r.Out, "用户 %s 的新密码: %s（只显示这一次）\n", username, password)
	return nil
}

func (r *Runner) readPassword() (string, error) {
	fmt.Fprint(r.Err, "新密码: ")
	password, err := r.readLine()
	// 空密码在 ResetPassword 中表示随机生成
	if err == nil && password == "" {
		err = service.ErrPasswordInvalid
	}
	return password, err
}

func (r *Runner) readLine() (string, error) {
	line, err := bufio.NewReader(r.In).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// confirm 提问并要求输入 y，没有输入时视为取消
func (r *Runner) confirm(question string) (bool, error) {
	fmt.Fprint(r.Err, question+" [y/N] ")
	answer, err := r.readLine()
	return strings.EqualFold(strings.TrimSpace(answer), "y"), err
}

func (r *Runner) disableHTTPS(dir string) error {
	db, err := r.loadAndOpen(dir)
	if err != nil {
		return err
	}
	settings := service.NewSettingService(db, service.NewWebCertificate(db, time.Now), time.Now)
	if err := settings.DisableHTTPS(); err != nil {
		return err
	}
	fmt.Fprintln(r.Out, "已关闭 HTTPS，面板在 1 分钟内生效，之后用 http:// 访问")
	return nil
}
