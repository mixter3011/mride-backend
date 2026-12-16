package models

import (
	"encoding/json"
	"time"
)

type Ride struct {
	ID                uint       `json:"id" gorm:"primaryKey"`
	UserID            uint       `json:"user_id" gorm:"not null;index"`
	VerifiedVehicleID *uint      `json:"-"`
	CarNumber         string     `json:"car_number" gorm:"size:20;not null"`
	CarModel          string     `json:"car_model" gorm:"size:50;not null"`
	PassengerCount    int        `json:"passenger_count" gorm:"not null;check:passenger_count > 0 AND passenger_count <= 8"`
	Price             *float64   `json:"price" gorm:"check:price >= 0"`
	FromLocation      string     `json:"from_location" gorm:"size:255;not null"`
	ToLocation        string     `json:"to_location" gorm:"size:255;not null"`
	FromLatitude      float64    `json:"from_latitude" gorm:"not null"`
	FromLongitude     float64    `json:"from_longitude" gorm:"not null"`
	ToLatitude        float64    `json:"to_latitude" gorm:"not null"`
	ToLongitude       float64    `json:"to_longitude" gorm:"not null"`
	DepartureTime     time.Time  `json:"departure_time" gorm:"not null;index"`
	Status            string     `json:"status" gorm:"size:20;default:'active';index"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	EstimatedDuration int        `json:"estimated_duration,omitempty"`

	User       User            `json:"driver,omitempty" gorm:"foreignKey:UserID"`
	Passengers []RidePassenger `json:"passengers,omitempty" gorm:"foreignKey:RideID"`
}
type RidePassenger struct {
	ID          uint      `json:"id" gorm:"primaryKey"`
	RideID      uint      `json:"ride_id" gorm:"not null;index"`
	PassengerID uint      `json:"passenger_id" gorm:"not null;index"`
	Status      string    `json:"status" gorm:"size:20;default:'active'"`
	CreatedAt   time.Time `json:"joined_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Ride      Ride `json:"ride,omitempty" gorm:"foreignKey:RideID"`
	Passenger User `json:"passenger,omitempty" gorm:"foreignKey:PassengerID"`
}
type CreateRideReq struct {
	CarNumber      string    `json:"car_number" binding:"required,min=1,max=20"`
	CarModel       string    `json:"car_model" binding:"required,min=1,max=50"`
	PassengerCount int       `json:"passenger_count" binding:"required,min=1,max=8"`
	Price          *float64  `json:"price"`
	FromLocation   string    `json:"from_location" binding:"required,min=3,max=255"`
	ToLocation     string    `json:"to_location" binding:"required,min=3,max=255"`
	DepartureTime  time.Time `json:"departure_time" binding:"required"`
}
type SearchRidesReq struct {
	From string `form:"from"`
	To   string `form:"to"`
}

type SearchByLocationReq struct {
	FromLatitude  float64 `form:"from_lat" binding:"required"`
	FromLongitude float64 `form:"from_lng" binding:"required"`
	ToLatitude    float64 `form:"to_lat" binding:"required"`
	ToLongitude   float64 `form:"to_lng" binding:"required"`
	RadiusKM      float64 `form:"radius"`
}
type NearbyRidesReq struct {
	FromLatitude        float64 `json:"from_latitude" binding:"required"`
	FromLongitude       float64 `json:"from_longitude" binding:"required"`
	ToLatitude          float64 `json:"to_latitude" binding:"required"`
	ToLongitude         float64 `json:"to_longitude" binding:"required"`
	RadiusKM            float64 `json:"radius_km"`
	MaxRouteDeviationKM float64 `json:"max_route_deviation_km"`
	WindowHours         int     `json:"window_hours"`
	PickupOnly          bool    `json:"-"`
}
type RideResp struct {
	Ride              Ride     `json:"ride"`
	User              User     `json:"driver"`
	JoinedUsers       []User   `json:"joined_users,omitempty"`
	AvailableSeats    int      `json:"available_seats"`
	HasPassengers     bool     `json:"has_passengers"`
	MatchScore        float64  `json:"match_score,omitempty"`
	PickupDistanceKm  float64  `json:"pickup_distance_km,omitempty"`
	DropoffDistanceKm float64  `json:"dropoff_distance_km,omitempty"`
	MyRole            string   `json:"my_role,omitempty"`
	MyStatus          string   `json:"my_status,omitempty"`
	HeadingDeg        *float64 `json:"heading_deg,omitempty"`
	DistanceM         *int     `json:"distance_m,omitempty"`
	IsLive            *bool    `json:"is_live,omitempty"`
}

func (r Ride) SharesContactDetails() bool {
	return r.Status == "active" || r.Status == "scheduled" || r.Status == "started"
}

// MarshalJSON keeps legacy phone keys nullable and only fills them for co-travellers.
func (r RideResp) MarshalJSON() ([]byte, error) {
	type rideResponse RideResp
	if r.MyRole != "passenger" || !r.Ride.SharesContactDetails() {
		r.User.Phone = nil
		r.Ride.User.Phone = nil
		r.User.PhoneVerified = false
		r.Ride.User.PhoneVerified = false
	}
	if r.MyRole != "driver" || !r.Ride.SharesContactDetails() {
		r.JoinedUsers = append([]User(nil), r.JoinedUsers...)
		for i := range r.JoinedUsers {
			r.JoinedUsers[i].Phone = nil
			r.JoinedUsers[i].PhoneVerified = false
		}
	}
	return json.Marshal(rideResponse(r))
}

type RideContact struct {
	ID        uint      `json:"id"`
	FullName  string    `json:"full_name"`
	AvatarURL *string   `json:"avatar_url"`
	Role      string    `json:"role"`
	JoinedAt  time.Time `json:"joined_at"`
	// The outer pointer controls visibility and the inner pointer preserves a stored NULL.
	Phone **string `json:"phone,omitempty"`
}

type RideDetailSummary struct {
	ID             uint        `json:"id"`
	UserID         uint        `json:"user_id"`
	CarNumber      string      `json:"car_number"`
	MaskedPlate    string      `json:"masked_plate"`
	CarModel       string      `json:"car_model"`
	PassengerCount int         `json:"passenger_count"`
	Price          *float64    `json:"price"`
	FromLocation   string      `json:"from_location"`
	FromLatitude   float64     `json:"from_latitude"`
	FromLongitude  float64     `json:"from_longitude"`
	ToLocation     string      `json:"to_location"`
	ToLatitude     float64     `json:"to_latitude"`
	ToLongitude    float64     `json:"to_longitude"`
	Pickup         PlacePoint  `json:"pickup"`
	Destination    PlacePoint  `json:"destination"`
	DepartureTime  time.Time   `json:"departure_time"`
	Status         string      `json:"status"`
	Driver         RideContact `json:"driver"`
}

type RideDetail struct {
	Ride           RideDetailSummary `json:"ride"`
	Driver         RideContact       `json:"driver"`
	Roster         []RideContact     `json:"roster,omitempty"`
	JoinedUsers    []RideContact     `json:"joined_users,omitempty"`
	AvailableSeats int               `json:"available_seats"`
	HasPassengers  bool              `json:"has_passengers"`
	MyRole         string            `json:"my_role"`
}
type JoinedRidesResp struct {
	CreatedRides []RideResp `json:"created_rides"`
	JoinedRides  []RideResp `json:"joined_rides"`
}
type GeocodingResp struct {
	Results []struct {
		Geometry struct {
			Location struct {
				Lat float64 `json:"lat"`
				Lng float64 `json:"lng"`
			} `json:"location"`
		} `json:"geometry"`
	} `json:"results"`
	Status string `json:"status"`
}
type StartRideReq struct {
	EstimatedDuration int     `json:"estimated_duration" binding:"required,min=1,max=600"`
	Latitude          float64 `json:"latitude"`
	Longitude         float64 `json:"longitude"`
}
type RideStatusUpdateReq struct {
	RemainingTime int     `json:"remaining_time"`
	CurrentLat    float64 `json:"current_lat"`
	CurrentLng    float64 `json:"current_lng"`
}
type RideProgressResp struct {
	RideID            uint       `json:"ride_id"`
	Status            string     `json:"status"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	EstimatedDuration int        `json:"estimated_duration"`
	RemainingTime     int        `json:"remaining_time"`
	ProgressPercent   float64    `json:"progress_percent"`
	CurrentLocation   struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"current_location,omitempty"`
}
