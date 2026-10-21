// Package service 是业务层：编排用例、表达规则，不关心 HTTP/gRPC/MySQL。
//
// 三个设计要点（也是简历上要讲的三句）：
//  1. 业务规则集中在 model（实体不变量）与这里（用例编排），
//     所以 HTTP 与 gRPC 两个入口共享同一套逻辑，不会各写一份；
//  2. 依赖用**接口**注入（仓储、缓存、消息），测试可以全内存跑；
//  3. 用"策略 + 工厂"处理计费方式、用"责任链"处理投放过滤 —— 加一种计费/加一个过滤条件
//     都是新增文件，而不是在 if/else 里再塞一层。
package application

import "errors"

var (
	// ErrInvalidCredentials 用户名或密码错误。
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	// ErrUsernameTaken 用户名已存在。
	ErrUsernameTaken = errors.New("用户名已存在")
	// ErrWeakPassword 密码太短。
	ErrWeakPassword = errors.New("密码至少 8 位")
	// ErrAdNotFound 广告不存在。
	ErrAdNotFound = errors.New("广告不存在")
	// ErrForbidden 无权操作该资源。
	ErrForbidden = errors.New("无权操作")
	// ErrNoAdFill 没有广告可投（正常业务结果，不是故障）。
	ErrNoAdFill = errors.New("没有可用广告")
	// ErrInvalidClick 点击凭证无效或已过期。
	ErrInvalidClick = errors.New("点击凭证无效")
	// ErrInvalidInput 参数不合法。
	ErrInvalidInput = errors.New("参数不合法")
)
