package account

// 本文件只放**接口契约**（请求/响应结构），不放执行逻辑。

type registerRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type accountResponse struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	BalanceFen int64  `json:"balance_fen"`
}

// accountBrief 是登录响应里嵌的精简账户。
type accountBrief struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type loginResponse struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresIn   int          `json:"expires_in"`
	Account     accountBrief `json:"account"`
}
