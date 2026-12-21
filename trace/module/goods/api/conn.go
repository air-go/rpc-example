package api

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	goRedis "github.com/go-redis/redis/v8"
	"github.com/why444216978/go-util/nopanic"

	"github.com/air-go/rpc-example/trace/module/goods/respository"
	goodsService "github.com/air-go/rpc-example/trace/module/goods/service"
	"github.com/air-go/rpc/library/cache"
	"github.com/air-go/rpc/library/logger"
	rpcRedis "github.com/air-go/rpc/library/redis"
	"github.com/air-go/rpc/server/http/response"
)

// API 依赖在构造时注入，不直接引用 resource 全局
type API struct {
	goods  goodsService.GoodsInterface
	cache  cache.Cacher
	redis  *rpcRedis.RedisClient
	logger logger.Logger
}

func New(goods goodsService.GoodsInterface, cache cache.Cacher, rds *rpcRedis.RedisClient, l logger.Logger) *API {
	return &API{
		goods:  goods,
		cache:  cache,
		redis:  rds,
		logger: l,
	}
}

func (a *API) Do(c *gin.Context) {
	var (
		err   error
		goods respository.Test
	)

	ctx := c.Request.Context()

	goods, err = a.goods.CrudGoods(ctx)
	if err != nil {
		a.logger.Error(ctx, err.Error())
		response.ResponseJSON(c, response.ErrnoServer, goods, response.WrapToast(err.Error()))
		return
	}

	data := &Data{}

	g := nopanic.New(ctx)
	g.Go(func() (err error) {
		goods.Name = "golang"
		_, err = a.goods.GetGoodsName(ctx, 1)
		return
	})
	g.Go(func() (err error) {
		err = a.cache.GetData(ctx, "cache_key", time.Hour, time.Hour, GetDataA, data)
		return
	})
	g.Go(func() (err error) {
		result := make([]*goRedis.StringCmd, 0)
		pipe := a.redis.Pipeline()
		result = append(result, pipe.Get(ctx, "test"))
		result = append(result, pipe.Get(ctx, "test"))
		result = append(result, pipe.Get(ctx, "test"))
		_, _ = pipe.Exec(ctx)
		return
	})
	err = g.Wait()
	if err != nil {
		a.logger.Error(ctx, err.Error())
		response.ResponseJSON(c, response.ErrnoServer, goods, response.WrapToast(err.Error()))
		return
	}

	response.ResponseJSON(c, response.ErrnoSuccess, goods)
}

type Data struct {
	A string `json:"a"`
}

func GetDataA(ctx context.Context, _data interface{}) (err error) {
	data, ok := _data.(*Data)
	if !ok {
		err = errors.New("err assert")
		return
	}
	data.A = "a"
	return
}
