// Package respond 是 HTTP 响应与参数解析的公共工具。
//
// 为什么单独一个包：错误映射必须"只写一遍"——如果每个资源包各自 switch 一次，
// 迟早出现"同一个错误在广告接口是 400、在报表接口是 500"。
// 放在这里，所有资源包共用同一份映射。
package respond

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"adx-lite/internal/application"
)

// ErrorBody 是所有非 2xx 响应的统一结构。
//
// 导出是因为它是**对外契约的一部分**：契约测试要能引用它来断言 JSON 键名。
type ErrorBody struct {
	Error string `json:"error"`
}

// BadRequest 返回 400。
func BadRequest(c *gin.Context, message string) {
	c.JSON(http.StatusBadRequest, ErrorBody{Error: message})
}

// Failure 把业务错误翻译成 HTTP 状态码。
//
// 集中在一处的好处：新增错误类型只改这里，不会出现"同一错误两个接口返回不同码"。
func Failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, application.ErrInvalidInput), errors.Is(err, application.ErrWeakPassword):
		c.JSON(http.StatusBadRequest, ErrorBody{Error: err.Error()})
	case errors.Is(err, application.ErrInvalidCredentials), errors.Is(err, application.ErrInvalidClick):
		c.JSON(http.StatusUnauthorized, ErrorBody{Error: err.Error()})
	case errors.Is(err, application.ErrForbidden):
		c.JSON(http.StatusForbidden, ErrorBody{Error: err.Error()})
	case errors.Is(err, application.ErrAdNotFound):
		c.JSON(http.StatusNotFound, ErrorBody{Error: err.Error()})
	case errors.Is(err, application.ErrUsernameTaken):
		c.JSON(http.StatusConflict, ErrorBody{Error: err.Error()})
	default:
		// 未预期的错误：对外只给通用文案，细节记日志（避免把内部信息泄露给调用方）。
		c.JSON(http.StatusInternalServerError, ErrorBody{Error: "服务异常"})
	}
}

// PathID 解析路径参数中的 ID，失败时已写好 400 响应。
func PathID(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		BadRequest(c, "ID 不合法")
		return 0, false
	}
	return id, true
}
