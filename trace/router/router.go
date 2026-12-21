package router

import (
	"github.com/gin-gonic/gin"

	conn "github.com/air-go/rpc-example/trace/module/goods/api"
	goodsService "github.com/air-go/rpc-example/trace/module/goods/service"
	ping "github.com/air-go/rpc-example/trace/module/ping/api"
	test "github.com/air-go/rpc-example/trace/module/test/api"
	"github.com/air-go/rpc-example/trace/resource"
)

// RegisterRouter 注册路由，并在内部完成各模块 service -> api 的依赖组装
func RegisterRouter(server *gin.Engine) {
	// goods 模块
	goodsSvc := goodsService.New(resource.TestMySQLDB, resource.RedisDefault)
	goodsHandler := conn.New(goodsSvc, resource.RedisCache, resource.RedisDefault, resource.ServiceLogger)

	pingGroup := server.Group("/ping")
	{
		pingGroup.GET("", ping.Ping)
		pingGroup.GET("/rpc", ping.RPC)
	}

	testGroup := server.Group("/test")
	{
		testGroup.POST("/rpc", test.RPC)
		testGroup.POST("/rpc1", test.RPC1)
		testGroup.POST("/panic", test.Panic)
		testGroup.POST("/conn", goodsHandler.Do)
	}
}
