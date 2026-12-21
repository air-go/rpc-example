package loader

import (
	"context"
	"strings"
	"time"

	httpClient "github.com/air-go/rpc/client/http"
	"github.com/air-go/rpc/client/http/transport"
	"github.com/air-go/rpc/library/app"
	redisCache "github.com/air-go/rpc/library/cache/redis"
	"github.com/air-go/rpc/library/config"
	"github.com/air-go/rpc/library/etcd"
	redisLock "github.com/air-go/rpc/library/lock/redis"
	"github.com/air-go/rpc/library/logger"
	loggerGorm "github.com/air-go/rpc/library/logger/zap/gorm"
	loggerRedis "github.com/air-go/rpc/library/logger/zap/redis"
	loggerRPC "github.com/air-go/rpc/library/logger/zap/rpc"
	serviceLogger "github.com/air-go/rpc/library/logger/zap/service"
	"github.com/air-go/rpc/library/opentracing"
	"github.com/air-go/rpc/library/orm"
	"github.com/air-go/rpc/library/otel"
	otelJaeger "github.com/air-go/rpc/library/otel/exporters/jaeger"
	otelGorm "github.com/air-go/rpc/library/otel/gorm"
	otelRedis "github.com/air-go/rpc/library/otel/redis"
	"github.com/air-go/rpc/library/queue/rabbitmq"
	"github.com/air-go/rpc/library/redis"
	etcdRegistrar "github.com/air-go/rpc/library/registrar/etcd"
	"github.com/air-go/rpc/library/servicer/load"
	"github.com/air-go/rpc/server"
	"github.com/pkg/errors"
	"github.com/why444216978/go-util/assert"
	"github.com/why444216978/go-util/nopanic"
	"github.com/why444216978/go-util/sys"

	"github.com/air-go/rpc-example/trace/resource"
)

// Load load resource
func Load() (err error) {
	// TODO
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	_ = cancel

	if err = loadLogger(); err != nil {
		return
	}
	nopanic.RegisterRecoverCallback(func(re nopanic.RecoverData) {
		resource.ServiceLogger.DPanic(ctx, "recoverPanic",
			logger.Error(re.StackError.Error()),
			logger.Stack(re.StackError.Stack()))
	})

	if err = loadClientHTTP(); err != nil {
		return
	}

	if err = load.LoadGlobPattern(ctx, "services", "toml"); err != nil {
		return
	}

	if err = loadOpentelemetry(); err != nil {
		return
	}

	return

	// if err = loadJaeger(); err != nil {
	// 	return
	// }

	startMemDB()

	if resource.TestMySQLDB, err = loadORM("test_mysql"); err != nil {
		return
	}
	if resource.TestPgDB, err = loadORM("test_pgsql"); err != nil {
		return
	}
	if resource.RedisDefault, err = loadRedis("default_redis"); err != nil {
		return
	}

	if err = loadLock(); err != nil {
		return
	}
	if err = loadCache(); err != nil {
		return
	}

	return

	if err = loadRabbitMQ("default_rabbitmq"); err != nil {
		return
	}
	if err = loadEtcd(); err != nil {
		return
	}
	if err = loadRegistrar(); err != nil {
		return
	}

	return
}

func loadLogger() (err error) {
	cfg := &serviceLogger.Config{}

	if err = config.ReadConfig("log/service", "toml", &cfg); err != nil {
		return
	}

	if resource.ServiceLogger, err = serviceLogger.NewServiceLogger(app.Name(), cfg); err != nil {
		return
	}

	server.RegisterCloseFunc(resource.ServiceLogger.Close())

	return
}

// loadORM 读取 db 配置并初始化 orm，由配置中的 Driver 区分 mysql / postgres（为空时默认 mysql）
func loadORM(service string) (o *orm.Orm, err error) {
	cfg := &orm.Config{}
	logCfg := &loggerGorm.GormConfig{}

	if err = config.ReadConfig(service, "toml", cfg); err != nil {
		return
	}

	if err = config.ReadConfig("log/gorm", "toml", logCfg); err != nil {
		return
	}

	logCfg.ServiceName = cfg.ServiceName
	logger, err := loggerGorm.NewGorm(logCfg)
	if err != nil {
		return
	}
	server.RegisterCloseFunc(logger.Close())

	return orm.NewOrm(cfg,
		// orm.WithTrace(jaegerGorm.GormTrace),
		orm.WithTrace(otelGorm.NewOpentelemetryPlugin()),
		orm.WithLogger(logger),
	)
}

// loadRedis 读取 redis 配置并初始化 client，挂载 otel 与日志钩子
func loadRedis(service string) (rc *redis.RedisClient, err error) {
	cfg := &redis.Config{}
	logCfg := &loggerRedis.RedisConfig{}

	if err = config.ReadConfig(service, "toml", cfg); err != nil {
		return
	}
	if err = config.ReadConfig("log/redis", "toml", logCfg); err != nil {
		return
	}

	logCfg.ServiceName = cfg.ServiceName
	logCfg.Host = cfg.Host
	logCfg.Port = cfg.Port

	logger, err := loggerRedis.NewRedisLogger(logCfg)
	if err != nil {
		return
	}
	server.RegisterCloseFunc(logger.Close())

	if rc, err = redis.NewRedisClient(cfg); err != nil {
		return
	}
	// rc.AddHook(jaegerRedis.NewJaegerHook())
	rc.AddHook(otelRedis.NewOpentelemetryHook())
	rc.AddHook(logger)

	return
}

func loadRabbitMQ(service string) (err error) {
	cfg := &rabbitmq.Config{}
	if err = config.ReadConfig(service, "toml", cfg); err != nil {
		return
	}

	if resource.RabbitMQ, err = rabbitmq.New(cfg); err != nil {
		return
	}

	return
}

func loadLock() (err error) {
	resource.RedisLock, err = redisLock.New(resource.RedisDefault)
	return
}

func loadCache() (err error) {
	resource.RedisCache, err = redisCache.New(resource.RedisDefault, resource.RedisLock)
	return
}

func loadJaeger() (err error) {
	cfg := &opentracing.Config{}

	if err = config.ReadConfig("jaeger", "toml", cfg); err != nil {
		return
	}

	if _, _, err = opentracing.NewJaegerTracer(cfg, app.Name()); err != nil {
		return
	}

	return
}

func loadOpentelemetry() (err error) {
	cfg := &otelJaeger.JaegerConfig{}

	if err = config.ReadConfig("jaeger", "toml", cfg); err != nil {
		return
	}

	a, err := otelJaeger.NewJaeger(cfg)
	if err != nil {
		return
	}
	if err = otel.NewTracer(app.Name(), a.Exporter, otel.WithSampler(a.Sampler)); err != nil {
		return
	}
	return
}

func loadEtcd() (err error) {
	cfg := &etcd.Config{}

	if err = config.ReadConfig("etcd", "toml", cfg); err != nil {
		return
	}

	if resource.Etcd, err = etcd.NewClient(
		strings.Split(cfg.Endpoints, ";"),
		etcd.WithDialTimeout(cfg.DialTimeout),
	); err != nil {
		return
	}

	return
}

func loadRegistrar() (err error) {
	var localIP string

	if localIP, err = sys.LocalIP(); err != nil {
		return
	}

	if assert.IsNil(resource.Etcd) {
		err = errors.New("resource.Etcd is nil")
		return
	}

	if resource.Registrar, err = etcdRegistrar.NewRegistry(resource.Etcd.Client, app.RegistryName(), localIP, app.Port()); err != nil {
		return
	}

	if err = server.RegisterCloseFunc(resource.Registrar.DeRegister); err != nil {
		return
	}

	return
}

func loadClientHTTP() (err error) {
	cfg := &loggerRPC.RPCConfig{}
	if err = config.ReadConfig("log/rpc", "toml", cfg); err != nil {
		return
	}

	logger, err := loggerRPC.NewRPCLogger(cfg)
	if err != nil {
		return
	}
	server.RegisterCloseFunc(logger.Close())

	resource.ClientHTTP = transport.New(
		transport.WithLogger(logger),
		transport.WithBeforePlugins([]httpClient.BeforeRequestPlugin{
			// &httpClient.LogBeforePlugin{},
			// &httpClient.TimeoutBeforePlugin{},
			// &httpClient.OpentracingBeforePlugin{},
			&httpClient.OpentelemetryBeforePlugin{},
		}...))

	return
}
