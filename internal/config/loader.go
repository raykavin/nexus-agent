package config

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/pkg/viper"
)

var (
	ErrLoadingConfiguration = errors.New("error loading configuration")
)

func Load(configFile string, watch bool) (port.ConfigProvider, error) {
	loader, err := createConfigLoader(configFile, watch)
	if err != nil {
		return nil, errors.Join(ErrLoadingConfiguration, err)
	}

	cfg, err := loader.Load()
	if err != nil {
		return nil, errors.Join(ErrLoadingConfiguration, err)
	}

	return cfg, nil
}

func createConfigLoader(
	configFile string,
	watch bool,
) (*viper.Loader[config], error) {
	opts := viper.DefaultLoaderOptions[config]()

	baseName := filepath.Base(configFile)
	ext := filepath.Ext(baseName)
	filename := strings.TrimSuffix(baseName, ext)

	opts.ConfigName = filename
	opts.ConfigType = strings.TrimPrefix(ext, ".")
	opts.ConfigPaths = []string{filepath.Dir(configFile)}
	opts.WatchConfig = watch

	return viper.NewViper(opts), nil
}
