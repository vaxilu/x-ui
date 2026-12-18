package service

import (
	"errors"
	"unicode/utf8"

	"gorm.io/gorm"

	"x-ui/backend/model"
	"x-ui/proxy"
)

var ErrSyncInvalid = errors.New("同步内容不合法")

const (
	syncFieldMaxLen    = 64
	syncErrorMaxLen    = 500
	syncTrafficMaxByte = 1 << 50 // 一个用户一批流量的上限，防止累加溢出
)

// CoreSyncService 处理内核的同步：流量入账，生成它应运行的配置，汇总在线 IP
type CoreSyncService struct {
	db     *gorm.DB
	users  *UserService
	status *CoreStatusStore
}

func NewCoreSyncService(db *gorm.DB, users *UserService, status *CoreStatusStore) *CoreSyncService {
	return &CoreSyncService{db: db, users: users, status: status}
}

func (s *CoreSyncService) Sync(nodeID uint, core proxy.Core, req proxy.SyncRequest) (*proxy.SyncResponse, error) {
	if err := s.validate(req); err != nil {
		return nil, err
	}
	// 先入账再生成配置，刚用完流量的用户随即移出
	if err := s.addTraffic(nodeID, core, req.Batch, req.Traffic); err != nil {
		return nil, err
	}
	for i := range req.Errors {
		req.Errors[i].Msg = truncateRunes(req.Errors[i].Msg, syncErrorMaxLen)
	}
	s.status.Report(nodeID, core, CoreStatus{Version: req.Version, Online: req.Online, Errors: req.Errors})

	cfg, err := s.config(nodeID, core)
	if err != nil {
		return nil, err
	}
	revision, err := cfg.Revision()
	if err != nil {
		return nil, err
	}
	limited := make(map[uint]bool)
	for _, u := range cfg.Users {
		if u.DeviceLimit > 0 {
			limited[u.ID] = true
		}
	}
	resp := &proxy.SyncResponse{Revision: revision, Online: s.status.OnlineElsewhere(nodeID, core, limited)}
	if revision != req.Revision {
		resp.Config = cfg
	}
	return resp, nil
}

func (s *CoreSyncService) validate(req proxy.SyncRequest) error {
	if utf8.RuneCountInString(req.Version) > syncFieldMaxLen || len(req.Batch) > syncFieldMaxLen || (len(req.Traffic) > 0) != (req.Batch != "") {
		return ErrSyncInvalid
	}
	for _, t := range req.Traffic {
		if t.Up < 0 || t.Down < 0 || t.Up > syncTrafficMaxByte || t.Down > syncTrafficMaxByte {
			return ErrSyncInvalid
		}
	}
	return nil
}

// addTraffic 把一批流量累加到用户，同一批只入账一次。事务以写操作开始，同一内核的并发请求因此依次执行
func (s *CoreSyncService) addTraffic(nodeID uint, core proxy.Core, batch string, traffic []proxy.UserTraffic) error {
	if len(traffic) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		key := model.CoreBatch{NodeID: nodeID, Core: string(core)}
		res := tx.Model(&model.CoreBatch{}).Where(&key).Where("batch <> ?", batch).Update("batch", batch)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var count int64
			if err := tx.Model(&model.CoreBatch{}).Where(&key).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return nil
			}
			key.Batch = batch
			if err := tx.Create(&key).Error; err != nil {
				return err
			}
		}
		for _, t := range traffic {
			err := tx.Model(&model.User{}).Where("id = ?", t.UserID).UpdateColumns(map[string]any{
				"traffic_up":   gorm.Expr("traffic_up + ?", t.Up),
				"traffic_down": gorm.Expr("traffic_down + ?", t.Down),
			}).Error
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// config 生成节点上由 core 运行的全部内容，各列表按 ID 升序，内容不变时 Revision 不变
func (s *CoreSyncService) config(nodeID uint, core proxy.Core) (*proxy.NodeConfig, error) {
	cfg := &proxy.NodeConfig{Inbounds: []proxy.NodeInbound{}, Certificates: []proxy.Certificate{}, Users: []proxy.NodeUser{}}
	var rows []model.Inbound
	err := s.db.Where("node_id = ? AND core = ? AND enabled = ?", nodeID, string(core), true).Order("id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	var certIDs []uint
	for i := range rows {
		r, err := newInboundRecord(&rows[i])
		if err != nil {
			return nil, err
		}
		cfg.Inbounds = append(cfg.Inbounds, proxy.NodeInbound{ID: r.ID, Inbound: r.Inbound})
		if rows[i].CertificateID != 0 {
			certIDs = append(certIDs, rows[i].CertificateID)
		}
	}
	if len(certIDs) > 0 {
		var certs []model.Certificate
		if err := s.db.Select("id", "cert_pem", "key_pem").Where("id IN ?", certIDs).Order("id").Find(&certs).Error; err != nil {
			return nil, err
		}
		for _, c := range certs {
			cfg.Certificates = append(cfg.Certificates, proxy.Certificate{ID: c.ID, CertPEM: c.CertPEM, KeyPEM: c.KeyPEM})
		}
	}

	groups := s.db.Model(&model.NodeGroupMember{}).Select("group_id").Where("node_id = ?", nodeID)
	plans := s.db.Model(&model.PlanGroup{}).Select("plan_id").Where("group_id IN (?)", groups)
	users := s.db.Model(&model.User{}).Joins("LEFT JOIN plans ON plans.id = users.plan_id").
		Select("users.id, users.uuid, plans.speed_limit AS speed_mbps, plans.device_limit").
		Where("users.plan_id IN (?)", plans).Order("users.id")
	err = s.users.whereStatus(users, model.UserActive, s.users.now()).Scan(&cfg.Users).Error
	return cfg, err
}
