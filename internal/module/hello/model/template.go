package model

// Template 保存不同语言的称呼和标点，姓名只参与内存中的拼接。
type Template struct {
	Lang        string
	Prefix      string
	DefaultName string
	Suffix      string
}
