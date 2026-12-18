package service

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"gorm.io/gorm"

	"x-ui/backend/model"
)

// 续期、重新上传证书以及用命令关闭 HTTPS，最迟这么久后生效
const webCertificateTTL = time.Minute

var errHTTPSDisabled = errors.New("没有启用 HTTPS")

// WebCertificate 提供面板 HTTPS 使用的证书，缓存在内存中，可并发使用
type WebCertificate struct {
	db  *gorm.DB
	now func() time.Time

	mu        sync.Mutex
	checkedAt time.Time
	// 缓存的证书及其来源，没有启用 HTTPS 时 cert 为 nil
	id, revision uint
	cert         *tls.Certificate
}

func NewWebCertificate(db *gorm.DB, now func() time.Time) *WebCertificate {
	return &WebCertificate{db: db, now: now}
}

// Enabled 判断是否启用了 HTTPS
func (w *WebCertificate) Enabled() bool {
	return w.current() != nil
}

// GetCertificate 用于 tls.Config
func (w *WebCertificate) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	if cert := w.current(); cert != nil {
		return cert, nil
	}
	return nil, errHTTPSDisabled
}

// Invalidate 使下一次使用时重新读取，在修改设置后调用
func (w *WebCertificate) Invalidate() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.checkedAt = time.Time{}
}

// current 返回当前的证书。读取失败时继续使用缓存的，下次使用时再试
func (w *WebCertificate) current() *tls.Certificate {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := w.now(); w.checkedAt.IsZero() || now.Sub(w.checkedAt) >= webCertificateTTL {
		if err := w.refresh(); err != nil {
			log.Printf("读取面板的 HTTPS 证书: %v", err)
		} else {
			w.checkedAt = now
		}
	}
	return w.cert
}

func (w *WebCertificate) refresh() error {
	var settings Settings
	if err := settings.load(w.db); err != nil {
		return err
	}
	if settings.CertificateID == 0 {
		w.id, w.revision, w.cert = 0, 0, nil
		return nil
	}
	var row model.Certificate
	if err := w.db.Select("id", "revision").First(&row, settings.CertificateID).Error; err != nil {
		return fmt.Errorf("证书 %d: %w", settings.CertificateID, err)
	}
	if w.cert != nil && row.ID == w.id && row.Revision == w.revision {
		return nil
	}
	if err := w.db.Select("id", "revision", "cert_pem", "key_pem").First(&row, row.ID).Error; err != nil {
		return err
	}
	cert, err := tls.X509KeyPair([]byte(row.CertPEM), []byte(row.KeyPEM))
	if err != nil {
		return fmt.Errorf("证书 %d: %w", row.ID, err)
	}
	w.id, w.revision, w.cert = row.ID, row.Revision, &cert
	return nil
}
