package pagination

// Query 使用从一开始的页码，零值采用默认分页。
type Query struct {
	Page     int `form:"page" json:"page" validate:"min=0,max=1000000"`
	PageSize int `form:"page_size" json:"page_size" validate:"min=0,max=100"`
}

func (q Query) Normalize() Query {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Page > 1000000 {
		q.Page = 1000000
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}
	return q
}

func (q Query) Offset() int {
	q = q.Normalize()
	return (q.Page - 1) * q.PageSize
}

type Page[T any] struct {
	List  []T   `json:"list"`
	Total int64 `json:"total"`
	Query
}

func New[T any](q Query, list []T, total int64) Page[T] {
	if list == nil {
		list = []T{}
	}
	return Page[T]{List: list, Total: total, Query: q.Normalize()}
}
