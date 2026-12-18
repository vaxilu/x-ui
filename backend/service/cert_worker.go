package service

import (
	"context"
	"crypto/x509"
	"errors"
	"log"
	"sync"
	"time"

	"gorm.io/gorm"

	"x-ui/backend/model"
)

const (
	certCheckInterval = 10 * time.Minute
	certRetryBase     = time.Hour
	certRetryMax      = 24 * time.Hour
	certErrorMaxLen   = 2000
)

// certIssuer 由 ACMEIssuer 实现，测试里替换成假的实现
type certIssuer interface {
	Issue(req IssueRequest) (IssuedPEM, error)
	RenewAt(leaf *x509.Certificate, now time.Time) (time.Time, error)
}

// CertWorker 按 NextAttemptAt 申请和续期自动申请的证书，同一时间只运行一个申请任务
type CertWorker struct {
	db      *gorm.DB
	issuer  certIssuer
	now     func() time.Time
	trigger chan struct{}

	mu      sync.Mutex
	running uint
}

func NewCertWorker(db *gorm.DB, issuer certIssuer, now func() time.Time) *CertWorker {
	return &CertWorker{db: db, issuer: issuer, now: now, trigger: make(chan struct{}, 1)}
}

// Trigger 唤醒 worker 立即检查到期的证书，不阻塞
func (w *CertWorker) Trigger() {
	select {
	case w.trigger <- struct{}{}:
	default:
	}
}

// Issuing 判断该证书的申请任务是否正在运行
func (w *CertWorker) Issuing(id uint) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running == id
}

func (w *CertWorker) setRunning(id uint) {
	w.mu.Lock()
	w.running = id
	w.mu.Unlock()
}

// Run 在 ctx 结束前持续处理到期的证书：启动时、每隔 certCheckInterval、以及被 Trigger 时各检查一次
func (w *CertWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(certCheckInterval)
	defer ticker.Stop()
	for {
		w.runDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.trigger:
		}
	}
}

// runDue 依次处理所有 NextAttemptAt 已到的证书
func (w *CertWorker) runDue(ctx context.Context) {
	for ctx.Err() == nil {
		var due []model.Certificate
		err := w.db.Where("source = ? AND next_attempt_at <= ?", string(CertACME), w.now()).Order("next_attempt_at, id").Limit(1).Find(&due).Error
		if err != nil {
			log.Printf("查询待申请的证书: %v", err)
			return
		}
		if len(due) == 0 {
			return
		}
		cert := due[0]
		if err := w.process(&cert); err != nil {
			log.Printf("保存证书 %d 的申请结果: %v", cert.ID, err)
			return
		}
	}
}

// process 申请一张证书并保存结果。申请期间证书被修改了域名或密钥类型时丢弃本次结果，
// 修改时已安排了重新申请；证书被删除时也直接丢弃
func (w *CertWorker) process(cert *model.Certificate) error {
	w.setRunning(cert.ID)
	defer w.setRunning(0)

	started := w.now()
	issued, err := w.issue(cert)
	updates := map[string]any{"last_attempt_at": started}
	if err == nil {
		var parsed *issuedCert
		parsed, err = parseIssuedCert(issued.CertPEM, issued.KeyPEM)
		if err == nil {
			next := w.renewAt(cert, parsed)
			updates["cert_pem"], updates["key_pem"], updates["issuer"] = issued.CertPEM, issued.KeyPEM, truncateRunes(parsed.Issuer, nodeFieldMaxLen)
			updates["not_before"], updates["not_after"], updates["revision"] = parsed.NotBefore, parsed.NotAfter, gorm.Expr("revision + 1")
			updates["last_error"], updates["fail_count"], updates["next_attempt_at"] = "", 0, next
		}
	}
	if err != nil {
		cert.FailCount++
		updates["last_error"], updates["fail_count"] = truncateRunes(err.Error(), certErrorMaxLen), cert.FailCount
		updates["next_attempt_at"] = w.retryAt(cert, started)
	}
	return w.db.Model(&model.Certificate{}).
		Where("id = ? AND domains = ? AND key_type = ?", cert.ID, cert.Domains, cert.KeyType).
		Updates(updates).Error
}

func (w *CertWorker) issue(cert *model.Certificate) (IssuedPEM, error) {
	domains, err := decodeDomains(cert.Domains)
	if err != nil {
		return IssuedPEM{}, err
	}
	var account model.DNSAccount
	if err := w.db.First(&account, cert.DNSAccountID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return IssuedPEM{}, ErrDNSAccountNotFound
		}
		return IssuedPEM{}, err
	}
	creds, err := decodeCredentials(account.Credentials)
	if err != nil {
		return IssuedPEM{}, err
	}
	req := IssueRequest{Domains: domains, KeyType: CertKeyType(cert.KeyType), Provider: DNSProviderID(account.Provider), Credentials: creds}
	if cert.CertPEM != "" {
		if old, err := parseIssuedCert(cert.CertPEM, cert.KeyPEM); err == nil {
			req.Replaces = old.Leaf
		}
	}
	return w.issuer.Issue(req)
}

// renewAt 是签发成功后的下次续期时间：关闭自动续期时不安排；优先用 CA 的 ARI 建议。
// 至少在 certRetryBase 之后，避免有效期异常的证书刚签发就再次到期、反复申请
func (w *CertWorker) renewAt(cert *model.Certificate, parsed *issuedCert) *time.Time {
	if !cert.AutoRenew {
		return nil
	}
	now := w.now()
	at, err := w.issuer.RenewAt(parsed.Leaf, now)
	if err != nil || !at.After(now) || !at.Before(parsed.NotAfter) {
		at = fallbackRenewAt(parsed.NotBefore, parsed.NotAfter)
	}
	if earliest := now.Add(certRetryBase); at.Before(earliest) {
		at = earliest
	}
	return &at
}

// retryAt 是失败后的下次尝试时间：间隔按连续失败次数翻倍，最长 certRetryMax；
// 关闭自动续期且已有证书时不再重试，等待手动续期
func (w *CertWorker) retryAt(cert *model.Certificate, from time.Time) *time.Time {
	if !cert.AutoRenew && cert.CertPEM != "" {
		return nil
	}
	at := from.Add(certRetryDelay(cert.FailCount))
	return &at
}

func certRetryDelay(failCount uint) time.Duration {
	d := certRetryBase
	for i := uint(1); i < failCount && d < certRetryMax; i++ {
		d *= 2
	}
	return min(d, certRetryMax)
}
