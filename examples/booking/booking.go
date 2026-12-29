package router

import (
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
)

type seatRequest struct {
	Seat int `json:"seat" validate:"required,min=1,max=8" example:"3"`
}

type bookingPath struct {
	ID string `uri:"id" validate:"required,uuid4"`
}

type booking struct {
	ID   string `json:"id"`
	Seat int    `json:"seat"`
}

// 每个路由实例独立管理一场活动的八个座位。检查和占座在同一个临界区完成。
type reservations struct {
	mu   sync.Mutex
	byID map[string]booking
}

func (s *reservations) reserve(seat int) (booking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, current := range s.byID {
		if current.Seat == seat {
			return booking{}, errcode.Business(40901, errcode.Definition{HTTPStatus: 409, Msg: "座位已被预约", EN: "Seat already booked"}, nil)
		}
	}
	item := booking{ID: uuid.NewString(), Seat: seat}
	s.byID[item.ID] = item
	return item, nil
}

func (s *reservations) lookup(id string, cancel bool) (booking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.byID[id]
	if !ok {
		return booking{}, errcode.Business(40403, errcode.Definition{HTTPStatus: 404, Msg: "预约不存在", EN: "Booking not found"}, nil)
	}
	if cancel {
		delete(s.byID, id)
	}
	return item, nil
}

// RegisterBookings 复用业务组的中间件、校验器、响应格式和文档注册。
func RegisterBookings(api *gin.RouterGroup, h *httpkit.Handler) {
	store := &reservations{byID: make(map[string]booking)}
	create := func(c *gin.Context) {
		var req seatRequest
		if bad := h.Validator.JSON(c, &req); bad != nil {
			h.InvalidParams(c, bad)
			return
		}
		item, err := store.reserve(req.Seat)
		if err != nil {
			h.Fail(c, err, nil)
			return
		}
		h.Success(c, item)
	}
	h.Docs.Handle(api, "POST", "/bookings", create, openapi.Operation{Group: "预约", Summary: "预约座位", JSON: seatRequest{}, Response: booking{}, Errors: map[int]string{400: "参数无效", 409: "座位已被预约（40901）"}})
	for _, op := range []struct{ method, summary string }{{"GET", "查询预约"}, {"DELETE", "取消预约"}} {
		handler := func(c *gin.Context) {
			var path bookingPath
			if bad := h.Validator.Path(c, &path); bad != nil {
				h.InvalidParams(c, bad)
				return
			}
			item, err := store.lookup(path.ID, op.method == "DELETE")
			if err != nil {
				h.Fail(c, err, nil)
				return
			}
			h.Success(c, item)
		}
		h.Docs.Handle(api, op.method, "/bookings/:id", handler, openapi.Operation{Group: "预约", Summary: op.summary, Path: bookingPath{}, Response: booking{}, Errors: map[int]string{400: "参数无效", 404: "预约不存在（40403）"}})
	}
}
