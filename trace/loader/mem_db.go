package loader

import (
	"context"
	"fmt"
	"time"

	"github.com/alicebob/miniredis/v2"
	sqle "github.com/dolthub/go-mysql-server"
	"github.com/dolthub/go-mysql-server/memory"
	"github.com/dolthub/go-mysql-server/server"
	"github.com/pkg/errors"
	gormMysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"

	"github.com/air-go/rpc-example/trace/module/goods/respository"
	rpcServer "github.com/air-go/rpc/server"
)

// startMemDB 启动本地调试用的内存中间件，返回时各组件已就绪
// 仅提供 mysql 内存库（go-mysql-server），pgsql 暂无合适的纯 Go 内存实现，需连接外部实例（见 test_pgsql.toml）
func startMemDB() {
	startMySQL()

	startRedis()
}

var (
	dbName  = "test"
	address = "127.0.0.1"
	port    = 3306
	// 与 test_mysql.toml 保持一致
	mysqlUser     = "root"
	mysqlPassword = "123456"

	redisAddress = "127.0.0.1"
	redisPort    = 6379

	// memModels 内存库启动时需要按模型自动建表的列表，表结构以 respository 中的模型定义为准
	memModels = []interface{}{
		&respository.Test{},
	}
	// memSeeds 建表后写入的种子数据
	memSeeds = []interface{}{
		&respository.Test{ID: 1, GoodsID: 1, Name: "golang"},
	}
)

// startMySQL 启动空的内存库，再通过 gorm AutoMigrate 按 memModels 建表并写入 memSeeds
func startMySQL() {
	engine := sqle.NewDefault(memory.NewDBProvider(memory.NewDatabase(dbName)))

	config := server.Config{
		Protocol: "tcp",
		Address:  fmt.Sprintf("%s:%d", address, port),
	}
	s, err := server.NewDefaultServer(config, engine)
	if err != nil {
		panic(err)
	}

	// Start 会阻塞，放到协程中；建表在服务就绪后进行
	go func() {
		if err = s.Start(); err != nil {
			panic(err)
		}
	}()

	if err = initMySQLSchema(); err != nil {
		panic(err)
	}
}

// initMySQLSchema 等待内存库可连接后，按模型 AutoMigrate 建表并写入种子数据
func initMySQLSchema() (err error) {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=true",
		mysqlUser, mysqlPassword, address, port, dbName)

	// 服务监听可能稍晚于 Start 调用，这里做有限次重试
	var db *gorm.DB
	for i := 0; i < 30; i++ {
		db, err = gorm.Open(gormMysql.Open(dsn), &gorm.Config{
			Logger: gormLogger.Discard,
		})
		if err == nil {
			break
		}
		time.Sleep(time.Millisecond * 200)
	}
	if err != nil {
		return errors.Wrap(err, "connect mysql mem db error:")
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if err = db.AutoMigrate(memModels...); err != nil {
		return errors.Wrap(err, "auto migrate mysql mem db error:")
	}

	for _, seed := range memSeeds {
		if err = db.Create(seed).Error; err != nil {
			return errors.Wrap(err, "insert mysql mem db seed error:")
		}
	}

	return
}

// startRedis 启动 miniredis，固定监听 127.0.0.1:6379 与 default_redis.toml 保持一致
// StartAddr 返回时已在监听，无需额外等待
func startRedis() {
	s := miniredis.NewMiniRedis()
	if err := s.StartAddr(fmt.Sprintf("%s:%d", redisAddress, redisPort)); err != nil {
		panic(err)
	}

	// 进程退出时关闭
	_ = rpcServer.RegisterCloseFunc(func(ctx context.Context) error {
		s.Close()
		return nil
	})
}
