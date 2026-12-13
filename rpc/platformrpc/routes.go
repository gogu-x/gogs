package platformrpc

func (a *PfRpc) registerRoutes() {
	a.registerAuthRoutes()
	a.registerOrderRoutes()
}
