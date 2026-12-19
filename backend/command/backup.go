package command

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"x-ui/backend/config"
)

// backup 把配置和 sqlite 数据库打包到 dest，dest 为空时在当前目录按时间命名
func (r *Runner) backup(dir, dest string) (err error) {
	cfg, err := r.load(dir)
	if err != nil {
		return err
	}
	if dest == "" {
		dest = time.Now().Format("x-ui-backup-20060102-150405.tar.gz")
	}
	// 不覆盖已有的文件；内容有密码哈希、证书私钥和节点令牌，只允许自己读取
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(dest)
			return
		}
		fmt.Fprintln(r.Out, "已备份到 "+dest)
		if cfg.DB.Type == config.MySQL {
			fmt.Fprintf(r.Out, "备份中只有配置文件，MySQL 数据库请用 mysqldump 备份:\n  mysqldump -h %s -P %d -u %s -p %s > x-ui.sql\n", cfg.DB.Host, cfg.DB.Port, cfg.DB.User, cfg.DB.Name)
		}
	}()

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	if err := r.addFile(tw, config.FileName, filepath.Join(dir, config.FileName)); err != nil {
		return err
	}
	if cfg.DB.Type == config.SQLite {
		if err := r.addDatabase(tw, cfg, filepath.Dir(dest)); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// addDatabase 先在 tmpDir 下生成数据库的完整副本，面板正在写入时直接打包原文件可能得到损坏的数据
func (r *Runner) addDatabase(tw *tar.Writer, cfg config.Config, tmpDir string) error {
	db, err := r.open(cfg)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(tmpDir, ".x-ui-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	snapshot := filepath.Join(tmp, "x-ui.db")
	if err := cfg.DB.BackupSQLite(db, snapshot); err != nil {
		return err
	}
	// 数据库在配置目录里时保留相对路径，解压到配置目录就能恢复
	name, err := filepath.Rel(cfg.Dir, cfg.DB.Path)
	if err != nil || !filepath.IsLocal(name) {
		name = filepath.Base(cfg.DB.Path)
	}
	return r.addFile(tw, name, snapshot)
}

func (r *Runner) addFile(tw *tar.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(name), Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}
