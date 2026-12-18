package service

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"x-ui/backend/model"
	"x-ui/proxy"
)

var (
	ErrInboundNotFound   = errors.New("协议不存在")
	ErrInboundPortExists = errors.New("端口已被占用")
	ErrInboundInvalid    = errors.New("备注最长 255 个字符")
)

// InboundInput 是创建和修改入站时提交的内容：代理配置加上面板自己的字段
type InboundInput struct {
	proxy.Inbound
	Remark  string `json:"remark"`
	Enabled bool   `json:"enabled"`
}

// normalize 校验并整理输入，代理配置的错误为 *proxy.Error
func (in *InboundInput) normalize() error {
	in.Remark = strings.TrimSpace(in.Remark)
	if utf8.RuneCountInString(in.Remark) > nodeFieldMaxLen {
		return ErrInboundInvalid
	}
	return in.Inbound.Normalize()
}

// apply 把已校验的输入写进 m，JSON 列在这里编码
func (in *InboundInput) apply(m *model.Inbound) error {
	transport, err := json.Marshal(in.Transport)
	if err != nil {
		return err
	}
	security, err := json.Marshal(in.Security)
	if err != nil {
		return err
	}
	m.Port, m.Listen, m.Remark, m.Enabled = in.Port, in.Listen, in.Remark, in.Enabled
	m.Protocol, m.Core = string(in.Protocol), string(in.Core)
	m.Transport, m.Security, m.Settings = string(transport), string(security), string(in.Settings)
	m.CertificateID = 0
	if in.Security.TLS != nil {
		m.CertificateID = in.Security.TLS.CertificateID
	}
	return nil
}

// insert 在 nodeID 节点上创建已校验的入站，调用方负责确认节点存在
func (in *InboundInput) insert(tx *gorm.DB, nodeID uint) (*model.Inbound, error) {
	if err := in.checkPortFree(tx, nodeID, 0); err != nil {
		return nil, err
	}
	if err := in.checkCertificate(tx); err != nil {
		return nil, err
	}
	row := model.Inbound{NodeID: nodeID}
	if err := in.apply(&row); err != nil {
		return nil, err
	}
	if err := tx.Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// checkCertificate 检查 TLS 引用的证书存在且覆盖 server_name，错误为 *proxy.Error
func (in *InboundInput) checkCertificate(tx *gorm.DB) error {
	tls := in.Security.TLS
	if tls == nil {
		return nil
	}
	var cert model.Certificate
	err := tx.Select("id", "domains").First(&cert, tls.CertificateID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &proxy.Error{Field: "security.tls.certificate_id", Msg: "证书不存在"}
	}
	if err != nil {
		return err
	}
	domains, err := decodeDomains(cert.Domains)
	if err != nil {
		return err
	}
	if !domains.Covers(tls.ServerName) {
		return &proxy.Error{Field: "security.tls.server_name", Msg: "域名不在证书范围内"}
	}
	return nil
}

// InboundRecord 是解码后的入站
type InboundRecord struct {
	ID      uint
	NodeID  uint
	Remark  string
	Enabled bool
	proxy.Inbound
}

func newInboundRecord(m *model.Inbound) (*InboundRecord, error) {
	r := &InboundRecord{ID: m.ID, NodeID: m.NodeID, Remark: m.Remark, Enabled: m.Enabled}
	r.Port, r.Listen = m.Port, m.Listen
	r.Protocol, r.Core = proxy.Protocol(m.Protocol), proxy.Core(m.Core)
	r.Settings = json.RawMessage(m.Settings)
	if err := json.Unmarshal([]byte(m.Transport), &r.Transport); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(m.Security), &r.Security); err != nil {
		return nil, err
	}
	return r, nil
}

type InboundService struct {
	db *gorm.DB
}

func NewInboundService(db *gorm.DB) *InboundService {
	return &InboundService{db: db}
}

// List 返回节点的全部入站，节点不存在时返回 ErrNodeNotFound
func (s *InboundService) List(nodeID uint) ([]InboundRecord, error) {
	if err := s.checkNode(s.db, nodeID); err != nil {
		return nil, err
	}
	var rows []model.Inbound
	if err := s.db.Where(&model.Inbound{NodeID: nodeID}).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	records := make([]InboundRecord, len(rows))
	for i := range rows {
		r, err := newInboundRecord(&rows[i])
		if err != nil {
			return nil, err
		}
		records[i] = *r
	}
	return records, nil
}

func (s *InboundService) Create(nodeID uint, in InboundInput) (*InboundRecord, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	var row *model.Inbound
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkNode(tx, nodeID); err != nil {
			return err
		}
		var err error
		row, err = in.insert(tx, nodeID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return newInboundRecord(row)
}

// Update 整体替换入站配置，所属节点不变
func (s *InboundService) Update(id uint, in InboundInput) (*InboundRecord, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	var row model.Inbound
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if err := in.checkPortFree(tx, row.NodeID, id); err != nil {
			return err
		}
		if err := in.checkCertificate(tx); err != nil {
			return err
		}
		if err := in.apply(&row); err != nil {
			return err
		}
		return tx.Save(&row).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInboundNotFound
	}
	if err != nil {
		return nil, err
	}
	return newInboundRecord(&row)
}

func (s *InboundService) Delete(id uint) error {
	res := s.db.Delete(&model.Inbound{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrInboundNotFound
	}
	return nil
}

func (s *InboundService) checkNode(tx *gorm.DB, nodeID uint) error {
	var count int64
	if err := tx.Model(&model.Node{}).Where("id = ?", nodeID).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrNodeNotFound
	}
	return nil
}

// checkPortFree 检查端口是否被同一节点上 exceptID 以外的入站占用；唯一索引兜底并发写入
func (in *InboundInput) checkPortFree(tx *gorm.DB, nodeID uint, exceptID uint) error {
	var count int64
	err := tx.Model(&model.Inbound{}).Where("node_id = ? AND port = ? AND id <> ?", nodeID, in.Port, exceptID).Count(&count).Error
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrInboundPortExists
	}
	return nil
}
