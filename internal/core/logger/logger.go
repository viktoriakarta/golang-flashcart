package logger

import "go.uber.org/zap"

var log = zap.NewNop().Sugar()

func Init() error {
	l, err := zap.NewProduction()
	if err == nil {
		log = l.Sugar()
	}
	return err
}

func Sync() {
	_ = log.Sync()
}

func Info(msg string, kv ...any) {
	log.Infow(msg, kv...)
}

func Warn(msg string, kv ...any) {
	log.Warnw(msg, kv...)
}

func Error(msg string, kv ...any) {
	log.Errorw(msg, kv...)
}
