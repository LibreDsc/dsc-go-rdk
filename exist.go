package dsc

// ExistProperty models the canonical DSC _exist property. Embed it in a state
// struct to declare that instances can be created and removed:
//
//	type KeyValue struct {
//	    dsc.ExistProperty
//	    Key string `json:"key"`
//	}
//
// The schema generator flattens the embedded struct into an "_exist" boolean
// property with default true. An omitted _exist means the instance should
// exist ([ExistProperty.ShouldExist] encodes that default).
type ExistProperty struct {
	Exist *bool `json:"_exist,omitempty"`
}

// ShouldExist reports the desired existence, defaulting to true when _exist
// was not specified.
func (e *ExistProperty) ShouldExist() bool { return e.Exist == nil || *e.Exist }

// SetExist sets the _exist property explicitly.
func (e *ExistProperty) SetExist(v bool) { e.Exist = &v }

// existSetter is implemented by any struct embedding ExistProperty; used by
// NotFound to flag absence without reflection.
type existSetter interface{ SetExist(bool) }

// NotFound is the conventional Get return for a missing instance. If T (via
// pointer) embeds [ExistProperty], it returns the instance with _exist:false
// and no error — the DSC convention for "not present". Otherwise it returns
// a [NotFoundError] carrying the resource identifiers.
func NotFound[T any](instance T, resourceType string, identifiers ...string) (T, error) {
	if setter, ok := any(&instance).(existSetter); ok {
		setter.SetExist(false)
		return instance, nil
	}
	return instance, NewNotFoundError(resourceType, identifiers...)
}
