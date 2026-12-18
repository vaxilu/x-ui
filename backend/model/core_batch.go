package model

// CoreBatch 是一个节点上一个内核最后一次入账的流量批次，收到相同批次时不再累加
type CoreBatch struct {
	NodeID uint   `gorm:"primaryKey;autoIncrement:false"`
	Core   string `gorm:"primaryKey;size:32"`
	Batch  string `gorm:"size:64;not null"`
}
