package service

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"x-ui/backend/model"
)

var (
	ErrPlanNotFound     = errors.New("套餐不存在")
	ErrPlanNameExists   = errors.New("名称已存在")
	ErrPlanInvalid      = errors.New("名称不能为空，名称和备注最长 255 个字符，流量不能为负数，流量重置方式应为 never、month_start 或 user_day，限速最大 100000 Mbps，设备数最大 1000")
	ErrPlanGroupMissing = errors.New("分组不存在")
	ErrPlanInUse        = errors.New("套餐正在被用户使用")
)

const (
	planSpeedLimitMax  = 100000
	planDeviceLimitMax = 1000
)

// PlanInput 是创建和修改套餐时可填写的字段
type PlanInput struct {
	Name             string  `json:"name"`
	SubscriptionName *string `json:"subscription_name"`
	Remark           string  `json:"remark"`
	// 修改时整体替换
	GroupIDs     []uint `json:"group_ids"`
	TrafficLimit int64  `json:"traffic_limit"`
	// 为空时按 never
	TrafficReset model.TrafficReset `json:"traffic_reset"`
	SpeedLimit   uint               `json:"speed_limit"`
	DeviceLimit  uint               `json:"device_limit"`
}

func (in PlanInput) normalize() (PlanInput, error) {
	out := in
	out.Name, out.Remark = strings.TrimSpace(in.Name), strings.TrimSpace(in.Remark)
	out.GroupIDs = slices.Compact(slices.Sorted(slices.Values(in.GroupIDs)))
	out.TrafficReset = cmp.Or(in.TrafficReset, model.ResetNever)
	if out.Name == "" || utf8.RuneCountInString(out.Name) > nodeFieldMaxLen || utf8.RuneCountInString(out.Remark) > nodeFieldMaxLen ||
		out.TrafficLimit < 0 || !out.TrafficReset.Valid() || out.SpeedLimit > planSpeedLimitMax || out.DeviceLimit > planDeviceLimitMax {
		return out, ErrPlanInvalid
	}
	if in.SubscriptionName != nil {
		name, err := SubscriptionName(*in.SubscriptionName).normalize()
		if err != nil {
			return out, err
		}
		out.SubscriptionName = &name
	}
	return out, nil
}

// PlanRecord 是套餐及其分组（升序）和用户数
type PlanRecord struct {
	model.Plan
	GroupIDs  []uint
	UserCount int64
}

type PlanService struct {
	db  *gorm.DB
	now func() time.Time
}

func NewPlanService(db *gorm.DB, now func() time.Time) *PlanService {
	return &PlanService{db: db, now: now}
}

func (s *PlanService) List() ([]PlanRecord, error) {
	var plans []model.Plan
	if err := s.db.Order("id").Find(&plans).Error; err != nil {
		return nil, err
	}
	var members []model.PlanGroup
	if err := s.db.Order("plan_id, group_id").Find(&members).Error; err != nil {
		return nil, err
	}
	groups := make(map[uint][]uint)
	for _, m := range members {
		groups[m.PlanID] = append(groups[m.PlanID], m.GroupID)
	}
	var counts []struct {
		PlanID uint
		Count  int64
	}
	if err := s.db.Model(&model.User{}).Select("plan_id, COUNT(*) AS count").Group("plan_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	users := make(map[uint]int64, len(counts))
	for _, c := range counts {
		users[c.PlanID] = c.Count
	}
	records := make([]PlanRecord, len(plans))
	for i, p := range plans {
		records[i] = PlanRecord{Plan: p, GroupIDs: groups[p.ID], UserCount: users[p.ID]}
	}
	return records, nil
}

func (s *PlanService) Create(in PlanInput) (*PlanRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	record := PlanRecord{Plan: model.Plan{}, GroupIDs: in.GroupIDs}
	in.apply(&record.Plan)
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkNameFree(tx, in.Name, 0); err != nil {
			return err
		}
		if err := tx.Create(&record.Plan).Error; err != nil {
			return err
		}
		return s.setGroups(tx, record.ID, in.GroupIDs)
	})
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (s *PlanService) Update(id uint, in PlanInput) (*PlanRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	record := PlanRecord{GroupIDs: in.GroupIDs}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&record.Plan, id).Error; err != nil {
			return err
		}
		if err := s.checkNameFree(tx, in.Name, id); err != nil {
			return err
		}
		reset := record.TrafficReset
		in.apply(&record.Plan)
		if err := tx.Save(&record.Plan).Error; err != nil {
			return err
		}
		if record.TrafficReset != reset {
			schedule, err := newTrafficSchedule(tx, s.now())
			if err != nil {
				return err
			}
			if err := schedule.replan(tx, &record.Plan); err != nil {
				return err
			}
		}
		if err := s.setGroups(tx, id, in.GroupIDs); err != nil {
			return err
		}
		return tx.Model(&model.User{}).Where("plan_id = ?", id).Count(&record.UserCount).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPlanNotFound
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// Delete 删除没有用户的套餐及其分组关系
func (s *PlanService) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var users int64
		if err := tx.Model(&model.User{}).Where("plan_id = ?", id).Count(&users).Error; err != nil {
			return err
		}
		if users > 0 {
			return ErrPlanInUse
		}
		res := tx.Delete(&model.Plan{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrPlanNotFound
		}
		return tx.Where(&model.PlanGroup{PlanID: id}).Delete(&model.PlanGroup{}).Error
	})
}

func (in PlanInput) apply(p *model.Plan) {
	if in.SubscriptionName != nil {
		p.SubscriptionName = *in.SubscriptionName
	}
	p.Name, p.Remark = in.Name, in.Remark
	p.TrafficLimit, p.TrafficReset, p.SpeedLimit, p.DeviceLimit = in.TrafficLimit, in.TrafficReset, in.SpeedLimit, in.DeviceLimit
}

// setGroups 把套餐的分组整体替换为 groupIDs（已去重），其中有不存在的分组时返回 ErrPlanGroupMissing
func (s *PlanService) setGroups(tx *gorm.DB, planID uint, groupIDs []uint) error {
	if len(groupIDs) > 0 {
		var count int64
		if err := tx.Model(&model.NodeGroup{}).Where("id IN ?", groupIDs).Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(groupIDs)) {
			return ErrPlanGroupMissing
		}
	}
	if err := tx.Where(&model.PlanGroup{PlanID: planID}).Delete(&model.PlanGroup{}).Error; err != nil {
		return err
	}
	if len(groupIDs) == 0 {
		return nil
	}
	members := make([]model.PlanGroup, len(groupIDs))
	for i, g := range groupIDs {
		members[i] = model.PlanGroup{PlanID: planID, GroupID: g}
	}
	return tx.Create(&members).Error
}

// checkNameFree 检查名称是否被 exceptID 以外的套餐占用；唯一索引兜底并发创建
func (s *PlanService) checkNameFree(tx *gorm.DB, name string, exceptID uint) error {
	var count int64
	if err := tx.Model(&model.Plan{}).Where(&model.Plan{Name: name}).Where("id <> ?", exceptID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrPlanNameExists
	}
	return nil
}
