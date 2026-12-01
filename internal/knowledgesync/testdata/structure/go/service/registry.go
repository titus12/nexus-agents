package service

type Registry struct{}

func (r *Registry) Kickout(user string) {}

type Alt struct{}

func (a *Alt) Kickout() {}
