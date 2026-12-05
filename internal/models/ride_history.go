package models

import "time"

type RideHistoryItem struct {
	ID            uint      `json:"id"`
	FromLocation  string    `json:"from_location"`
	ToLocation    string    `json:"to_location"`
	DepartureTime time.Time `json:"departure_time"`
	Status        string    `json:"status"`
}

type RideHistoryPosition struct {
	DepartureTime time.Time `json:"departure_time"`
	ID            uint      `json:"id"`
}

type RideHistoryQuery struct {
	Role   string
	Status string
	Limit  int
	Before *RideHistoryPosition
}
