package services

import "math"

const earthRadiusKM = 6371.0

// MatchScore represents how well a ride/subscription matches a requester's search.
type MatchScore struct {
	Score           float64 // lower is better
	PickupDistance  float64 // km
	DropoffDistance float64 // km
	RouteDeviation  float64 // km — perpendicular distance of requester's pickup from driver's route line
}

// haversineDistance computes the great-circle distance in km between two lat/lng
// points using the Haversine formula.
func haversineDistance(lat1, lon1, lat2, lon2 float64) float64 {
	lat1Rad := lat1 * math.Pi / 180
	lon1Rad := lon1 * math.Pi / 180
	lat2Rad := lat2 * math.Pi / 180
	lon2Rad := lon2 * math.Pi / 180

	deltaLat := lat2Rad - lat1Rad
	deltaLon := lon2Rad - lon1Rad

	a := math.Sin(deltaLat/2)*math.Sin(deltaLat/2) +
		math.Cos(lat1Rad)*math.Cos(lat2Rad)*
			math.Sin(deltaLon/2)*math.Sin(deltaLon/2)
	a = math.Min(1, a)

	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))

	return earthRadiusKM * c
}

func wrapLongitude(longitude float64) float64 {
	return longitude - 360*math.Floor((longitude+180)/360)
}

// nearbyBox returns a conservative SQL filter for the spherical radius.
// prefix is an internal ride coordinate prefix, either "from" or "to".
func nearbyBox(prefix string, latitude, longitude, radiusKM float64) (string, []any) {
	const radians = math.Pi / 180
	angle := math.Min(math.Pi, radiusKM/earthRadiusKM+1e-12)
	deltaLat := angle / radians
	south, north := math.Max(-90, latitude-deltaLat), math.Min(90, latitude+deltaLat)
	clause := prefix + "_latitude BETWEEN ? AND ?"
	args := []any{south, north}
	if south == -90 || north == 90 {
		return clause, args
	}
	deltaLng := math.Asin(math.Min(1, math.Sin(angle)/math.Cos(latitude*radians))) / radians
	west, east := wrapLongitude(longitude-deltaLng), wrapLongitude(longitude+deltaLng)
	column := prefix + "_longitude"
	if west > east {
		clause += " AND (" + column + " >= ? OR " + column + " <= ?)"
	} else {
		clause += " AND " + column + " BETWEEN ? AND ?"
	}
	return clause, append(args, west, east)
}

func rideHeading(fromLat, fromLng, toLat, toLng float64) float64 {
	const radians = math.Pi / 180
	deltaLng := wrapLongitude(toLng-fromLng) * radians
	from, to := fromLat*radians, toLat*radians
	y := math.Sin(deltaLng) * math.Cos(to)
	x := math.Cos(from)*math.Sin(to) - math.Sin(from)*math.Cos(to)*math.Cos(deltaLng)
	return math.Mod(math.Atan2(y, x)/radians+360, 360)
}

// CalculateMatchScore scores a candidate ride against a requester's from/to coordinates.
// Weights: pickup proximity matters most, then dropoff proximity, then route deviation.
func CalculateMatchScore(reqFromLat, reqFromLng, reqToLat, reqToLng float64,
	rideFromLat, rideFromLng, rideToLat, rideToLng float64) MatchScore {

	pickupDist := haversineDistance(reqFromLat, reqFromLng, rideFromLat, rideFromLng)
	dropoffDist := haversineDistance(reqToLat, reqToLng, rideToLat, rideToLng)

	// Route deviation: perpendicular distance from the requester's pickup point
	// to the line segment between the driver's from/to points.
	routeDeviation := pointToSegmentDistance(reqFromLat, reqFromLng,
		rideFromLat, rideFromLng, rideToLat, rideToLng)

	weightPickup := 0.5
	weightDropoff := 0.3
	weightDeviation := 0.2

	score := weightPickup*pickupDist + weightDropoff*dropoffDist + weightDeviation*routeDeviation

	return MatchScore{
		Score:           score,
		PickupDistance:  pickupDist,
		DropoffDistance: dropoffDist,
		RouteDeviation:  routeDeviation,
	}
}

// pointToSegmentDistance computes the distance in km from a point (px, py) to
// the line segment defined by (ax, ay)→(bx, by), where coordinates are
// latitude/longitude.
//
// It uses an equirectangular projection (multiply lng delta by cos(avg lat) to
// correct for lat/lng not being equal-distance) to project into a locally-flat
// plane, computes the perpendicular distance there, then converts back to km
// using ~111.32 km per degree of latitude.
func pointToSegmentDistance(px, py, ax, ay, bx, by float64) float64 {
	py, by = wrapLongitude(py-ay), wrapLongitude(by-ay)
	ay = 0
	// Convert to a locally-flat coordinate system (units ≈ degrees scaled to km).
	avgLat := (px + ax + bx) / 3.0
	cosLat := math.Cos(avgLat * math.Pi / 180)

	// Scale all coordinates: x = lng * cosLat, y = lat (both in degrees)
	// then multiply by 111.32 at the end to get km.
	pxFlat := py * cosLat // lng of point
	pyFlat := px          // lat of point
	axFlat := ay * cosLat // lng of segment start
	ayFlat := ax          // lat of segment start
	bxFlat := by * cosLat // lng of segment end
	byFlat := bx          // lat of segment end

	dx := bxFlat - axFlat
	dy := byFlat - ayFlat

	// If segment is a single point, return distance to that point.
	lenSq := dx*dx + dy*dy
	if lenSq == 0 {
		ddx := pxFlat - axFlat
		ddy := pyFlat - ayFlat
		return math.Sqrt(ddx*ddx+ddy*ddy) * 111.32
	}

	// Parameter t of the projection of P onto line AB, clamped to [0,1].
	t := ((pxFlat-axFlat)*dx + (pyFlat-ayFlat)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}

	// Closest point on the segment.
	closestX := axFlat + t*dx
	closestY := ayFlat + t*dy

	ddx := pxFlat - closestX
	ddy := pyFlat - closestY

	return math.Sqrt(ddx*ddx+ddy*ddy) * 111.32
}
