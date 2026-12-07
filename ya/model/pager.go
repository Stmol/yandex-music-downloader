package model

type Pager struct {
	Total   int `json:"total"`
	PerPage int `json:"perPage"`
}
