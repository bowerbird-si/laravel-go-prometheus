package laravelprometheus_test

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-prometheus"
	"github.com/bowerbird-si/laravel-go-prometheus/laravelprometheus"
)

func ExampleNew() {
	registry := prometheus.NewRegistry()
	metrics, err := laravelprometheus.New(registry)
	if err != nil {
		panic(err)
	}

	_ = laravel.Options{
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.API.Prepend(metrics)
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Get("/items/{item}", func(*web.Request) *web.Response {
					return web.Text("Item")
				})
			},
			Bare: func(route *routing.Router, _ *config.Config) {
				route.Get("/metrics", func(*web.Request) *web.Response {
					return laravelprometheus.MetricsResponse(registry)
				})
			},
		},
	}
}
