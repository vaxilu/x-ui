package service

import (
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"x-ui/backend/model"
)

var (
	ErrGroupNotFound   = errors.New("分组不存在")
	ErrGroupNameExists = errors.New("名称已存在")
	ErrGroupInvalid    = errors.New("名称不能为空，各字段最长 255 个字符")
	ErrGroupInUse      = errors.New("分组正在被套餐使用")
)

// GroupInput 是创建和修改分组时可填写的字段
type GroupInput struct {
	Name   string `json:"name"`
	Remark string `json:"remark"`
}

func (in GroupInput) normalize() (GroupInput, error) {
	out := GroupInput{Name: strings.TrimSpace(in.Name), Remark: strings.TrimSpace(in.Remark)}
	if out.Name == "" || utf8.RuneCountInString(out.Name) > nodeFieldMaxLen || utf8.RuneCountInString(out.Remark) > nodeFieldMaxLen {
		return out, ErrGroupInvalid
	}
	return out, nil
}

// GroupRecord 是分组及其节点数
type GroupRecord struct {
	model.NodeGroup
	NodeCount int64
}

type NodeGroupService struct {
	db *gorm.DB
}

func NewNodeGroupService(db *gorm.DB) *NodeGroupService {
	return &NodeGroupService{db: db}
}

func (s *NodeGroupService) List() ([]GroupRecord, error) {
	var groups []model.NodeGroup
	if err := s.db.Order("id").Find(&groups).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		GroupID uint
		Count   int64
	}
	if err := s.db.Model(&model.NodeGroupMember{}).Select("group_id, COUNT(*) AS count").Group("group_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byGroup := make(map[uint]int64, len(counts))
	for _, c := range counts {
		byGroup[c.GroupID] = c.Count
	}
	records := make([]GroupRecord, len(groups))
	for i, g := range groups {
		records[i] = GroupRecord{NodeGroup: g, NodeCount: byGroup[g.ID]}
	}
	return records, nil
}

func (s *NodeGroupService) Create(in GroupInput) (*GroupRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	group := model.NodeGroup{Name: in.Name, Remark: in.Remark}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkNameFree(tx, in.Name, 0); err != nil {
			return err
		}
		return tx.Create(&group).Error
	})
	if err != nil {
		return nil, err
	}
	return &GroupRecord{NodeGroup: group}, nil
}

func (s *NodeGroupService) Update(id uint, in GroupInput) (*GroupRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	record := GroupRecord{}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&record.NodeGroup, id).Error; err != nil {
			return err
		}
		if err := s.checkNameFree(tx, in.Name, id); err != nil {
			return err
		}
		record.Name, record.Remark = in.Name, in.Remark
		if err := tx.Save(&record.NodeGroup).Error; err != nil {
			return err
		}
		return tx.Model(&model.NodeGroupMember{}).Where(&model.NodeGroupMember{GroupID: id}).Count(&record.NodeCount).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// Delete 删除分组及其节点关系，节点本身保留
func (s *NodeGroupService) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var plans int64
		if err := tx.Model(&model.PlanGroup{}).Where(&model.PlanGroup{GroupID: id}).Count(&plans).Error; err != nil {
			return err
		}
		if plans > 0 {
			return ErrGroupInUse
		}
		res := tx.Delete(&model.NodeGroup{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrGroupNotFound
		}
		return tx.Where(&model.NodeGroupMember{GroupID: id}).Delete(&model.NodeGroupMember{}).Error
	})
}

// checkNameFree 检查名称是否被 exceptID 以外的分组占用；唯一索引兜底并发创建
func (s *NodeGroupService) checkNameFree(tx *gorm.DB, name string, exceptID uint) error {
	var count int64
	if err := tx.Model(&model.NodeGroup{}).Where(&model.NodeGroup{Name: name}).Where("id <> ?", exceptID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrGroupNameExists
	}
	return nil
}
