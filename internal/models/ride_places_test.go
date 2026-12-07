package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRideJSONIncludesCanonicalAndLegacyPoints(t *testing.T) {
	body, err := json.Marshal(Ride{
		FromLocation: "Pickup", FromLatitude: 20, FromLongitude: 30,
		ToLocation: "Destination", ToLatitude: 40, ToLongitude: 50,
	})
	require.NoError(t, err)
	var decoded struct {
		FromLocation string     `json:"from_location"`
		ToLatitude   float64    `json:"to_latitude"`
		Pickup       PlacePoint `json:"pickup"`
		Destination  PlacePoint `json:"destination"`
	}
	require.NoError(t, json.Unmarshal(body, &decoded))
	require.Equal(t, decoded.FromLocation, decoded.Pickup.Address)
	require.Equal(t, decoded.ToLatitude, decoded.Destination.Latitude)
	require.Equal(t, PlacePoint{Address: "Pickup", Latitude: 20, Longitude: 30}, decoded.Pickup)
	require.Equal(t, PlacePoint{Address: "Destination", Latitude: 40, Longitude: 50}, decoded.Destination)
}
