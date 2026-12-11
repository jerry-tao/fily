package face

func faceTurn(x1, y1, x2, y2, noseX, noseY float32) *float32 {
	dx, dy := x2-x1, y2-y1
	lengthSquared := dx*dx + dy*dy
	if lengthSquared < 4 {
		return nil
	}
	turn := ((noseX-(x1+x2)/2)*dx + (noseY-(y1+y2)/2)*dy) / lengthSquared
	turn = max(-1, min(1, turn))
	return &turn
}
