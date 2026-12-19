package command

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"x-ui/backend/config"
	"x-ui/backend/service"
	"x-ui/proxy"
)

const (
	// unit 是安装脚本创建的系统服务
	unit             = "x-ui"
	installScriptURL = "https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh"
)

// exec 运行系统命令，输入输出直接交给它
func (r *Runner) exec(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = r.In, r.Out, r.Err
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("执行 %s 失败: %w", name, err)
	}
	return nil
}

// state 返回 systemctl is-active 的结果；服务没有运行时它的退出码不为 0，但仍会输出状态
func (r *Runner) state() string {
	out, err := exec.Command("systemctl", "is-active", unit).Output()
	if s := strings.TrimSpace(string(out)); s != "" {
		return s
	}
	return err.Error()
}

// control 启动、停止或重启面板
func (r *Runner) control(action string) error {
	if err := r.exec("systemctl", action, unit); err != nil {
		return err
	}
	if action == "stop" {
		fmt.Fprintln(r.Out, "面板已停止")
		return nil
	}
	// 启动失败的进程会立即退出，稍等再看状态
	time.Sleep(2 * time.Second)
	if r.state() != "active" {
		return errors.New("面板启动失败，执行 x-ui log 查看原因")
	}
	fmt.Fprintln(r.Out, "面板正在运行")
	return nil
}

func (r *Runner) status(dir string) error {
	cfg, err := r.load(dir)
	if err != nil {
		return err
	}
	// 只有默认目录的面板由系统服务运行
	if dir == config.DefaultDir {
		state := r.state()
		switch state {
		case "active":
			state = "正在运行"
		case "inactive":
			state = "已停止"
		case "activating", "failed":
			state = "启动失败，执行 x-ui log 查看原因"
		}
		fmt.Fprintln(r.Out, "状态:     "+state)
	}
	fmt.Fprintln(r.Out, "版本:     "+r.Version)
	fmt.Fprintln(r.Out, "监听地址: "+cfg.Web.Listen)
	fmt.Fprintln(r.Out, "HTTPS:    "+r.https(cfg))
	fmt.Fprintln(r.Out, "数据库:   "+cfg.DB.String())
	fmt.Fprintln(r.Out, "配置目录: "+cfg.Dir)
	return nil
}

func (r *Runner) https(cfg config.Config) string {
	db, err := r.open(cfg)
	if err != nil {
		return "未知，" + err.Error()
	}
	settings, err := service.NewSettingService(db, service.NewWebCertificate(db, time.Now), time.Now).Get()
	switch {
	case err != nil:
		return "未知，" + err.Error()
	case settings.CertificateID != 0:
		return "已启用"
	}
	return "未启用"
}

func (r *Runner) setPort(dir, value string) error {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return errors.New("端口应为 1-65535")
	}
	cfg, err := r.load(dir)
	if err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(cfg.Web.Listen)
	if err != nil {
		return fmt.Errorf("当前的监听地址不正确: %w", err)
	}
	listen := net.JoinHostPort(host, strconv.FormatUint(port, 10))
	if listen == cfg.Web.Listen {
		fmt.Fprintf(r.Out, "面板端口已经是 %d\n", port)
		return nil
	}
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("端口 %d 不能使用: %w", port, err)
	}
	l.Close()
	ok, err := r.confirm("修改端口后，需要在每个节点上重新运行安装命令，用户需要重新导入订阅。确定修改？")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已取消")
	}
	if err := cfg.SetListen(listen); err != nil {
		return err
	}
	fmt.Fprintf(r.Out, "面板端口已改为 %d\n", port)
	if dir != config.DefaultDir || r.state() != "active" {
		fmt.Fprintln(r.Out, "重新启动面板后生效")
		return nil
	}
	return r.control("restart")
}

func (r *Runner) update(version string) error {
	// 安装脚本的参数也可以是 uninstall，所以只接受数字开头的版本号
	if version != "" && (version[0] < '0' || version[0] > '9' || !proxy.ValidVersion(version)) {
		return fmt.Errorf("版本号 %q 不正确，应类似 1.0.0", version)
	}
	if version == "" {
		version = "latest"
	}
	return r.install(version)
}

func (r *Runner) uninstall() error {
	ok, err := r.confirm("确定卸载面板？配置和数据会保留在 " + config.DefaultDir)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已取消")
	}
	return r.install("uninstall")
}

// install 下载并运行安装脚本
func (r *Runner) install(arg string) error {
	script, err := r.download(installScriptURL)
	if err != nil {
		return fmt.Errorf("下载安装脚本失败，请确认服务器能访问 GitHub: %w", err)
	}
	return r.exec("bash", "-c", script, "install-panel.sh", arg)
}

func (r *Runner) download(url string) (string, error) {
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New(resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}
