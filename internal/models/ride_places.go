package models

import "encoding/json"

func (r Ride) PickupPoint() PlacePoint {
	return PlacePoint{Address: r.FromLocation, Latitude: r.FromLatitude, Longitude: r.FromLongitude}
}

func (r Ride) DestinationPoint() PlacePoint {
	return PlacePoint{Address: r.ToLocation, Latitude: r.ToLatitude, Longitude: r.ToLongitude}
}

func (r Ride) MarshalJSON() ([]byte, error) {
	type fields Ride
	return json.Marshal(struct {
		fields
		Pickup      PlacePoint `json:"pickup"`
		Destination PlacePoint `json:"destination"`
	}{
		fields: fields(r), Pickup: r.PickupPoint(), Destination: r.DestinationPoint(),
	})
}
