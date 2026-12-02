package entity

// Stats contains the total number of shortened URLs and their unique owners
type Stats struct {
	URLs  int `json:"urls"`
	Users int `json:"users"`
}
