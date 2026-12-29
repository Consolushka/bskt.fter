package http

// Endpoint описывает запрос без ключа доступа и других секретов.
type Endpoint struct {
	// URL хранит полный адрес запроса.
	URL string
	// APIKeyHeader указывает имя заголовка для ключа или пустую строку для открытого API.
	APIKeyHeader string
}

// RequiresKey сообщает, нужно ли передавать ключ в заголовке запроса.
func (e Endpoint) RequiresKey() bool {
	return e.APIKeyHeader != ""
}
