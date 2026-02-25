package structure

import "math"

// LatticeParams holds derived lattice parameters.
type LatticeParams struct {
	A      float64 `json:"a"`
	B      float64 `json:"b"`
	C      float64 `json:"c"`
	Alpha  float64 `json:"alpha"`
	Beta   float64 `json:"beta"`
	Gamma  float64 `json:"gamma"`
	Volume float64 `json:"volume"`
}

// BaseToLatticeParams computes lattice parameters from a 3x3 matrix.
// Matrix rows are lattice vectors: [[a1,a2,a3],[b1,b2,b3],[c1,c2,c3]].
func BaseToLatticeParams(m [3][3]float64) LatticeParams {
	a := norm(m[0])
	b := norm(m[1])
	c := norm(m[2])
	alpha := degrees(math.Acos(clamp(dot(m[1], m[2])/(b*c), -1, 1)))
	beta := degrees(math.Acos(clamp(dot(m[0], m[2])/(a*c), -1, 1)))
	gamma := degrees(math.Acos(clamp(dot(m[0], m[1])/(a*b), -1, 1)))
	volume := math.Abs(det(m))
	return LatticeParams{
		A: a, B: b, C: c,
		Alpha: alpha, Beta: beta, Gamma: gamma,
		Volume: volume,
	}
}

// FracToCart converts fractional coordinates to Cartesian using the lattice matrix.
// cart = frac * M^T  (row-vector convention).
func FracToCart(m [3][3]float64, frac [3]float64) [3]float64 {
	return [3]float64{
		frac[0]*m[0][0] + frac[1]*m[1][0] + frac[2]*m[2][0],
		frac[0]*m[0][1] + frac[1]*m[1][1] + frac[2]*m[2][1],
		frac[0]*m[0][2] + frac[1]*m[1][2] + frac[2]*m[2][2],
	}
}

func norm(v [3]float64) float64 {
	return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
}

func dot(a, b [3]float64) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

func det(m [3][3]float64) float64 {
	return m[0][0]*(m[1][1]*m[2][2]-m[1][2]*m[2][1]) -
		m[0][1]*(m[1][0]*m[2][2]-m[1][2]*m[2][0]) +
		m[0][2]*(m[1][0]*m[2][1]-m[1][1]*m[2][0])
}

func degrees(rad float64) float64 {
	return rad * 180 / math.Pi
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
