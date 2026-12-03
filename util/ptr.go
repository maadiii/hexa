package util

func PtrOf[T comparable](v T) *T {
	var zero T
	if zero == v {
		return nil
	}

	return &v
}

func PtrOr[T comparable](v T, fallback *T) *T {
	var zero T
	if zero == v {
		return fallback
	}

	return &v
}

func ValueOf[T any](v *T) T {
	if v != nil {
		return *v
	}

	var zero T

	return zero
}

func ValueOr[T any](v *T, fallback T) T {
	if v == nil {
		return fallback
	}

	return *v
}

func IsNil[T any](v *T) bool {
	return v == nil
}
