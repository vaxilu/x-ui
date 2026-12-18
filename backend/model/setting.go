package model

type Setting struct {
	Key   string `gorm:"size:64;primaryKey"`
	Value string `gorm:"type:text;not null"`
}
