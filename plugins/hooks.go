package _plugin

import (
	"encoding/json"
	"log/slog"
	"sync"

	_function "github.com/BANKA2017/tbsign_go/functions"
	"github.com/BANKA2017/tbsign_go/model"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PluginListType map[string]Plugin

var PluginList = make(PluginListType)
var PluginOptionValidatorMap = _function.NewKV[string, *_function.OptionRule]()

func (list PluginListType) Register(plugin Plugin) {
	list[plugin.GetInfo().Name] = plugin
}

type PluginEndpointStruct struct {
	Method   string
	Path     string
	Function echo.HandlerFunc
}

type PluginSettingOption struct {
	OptionName   string                `json:"option_name"`
	OptionNameCN string                `json:"option_name_cn"`
	Validate     *_function.OptionRule `json:"-"`
}

type PluginInfo struct {
	Name              string
	PluginNameCN      string `json:"plugin_name_cn"`
	PluginNameCNShort string `json:"plugin_name_cn_short"`
	PluginNameFE      string `json:"plugin_name_fe"`

	Version        string
	Options        map[string]string
	SettingOptions map[string]PluginSettingOption
	Info           model.TcPlugin
	Test           bool
	Core           bool
	Deprecated     bool
	Endpoints      []PluginEndpointStruct

	// cron
	Active bool
	// CronJobID      string
	RandomDuration bool
	sync.Mutex
}

type Plugin interface {
	PluginHooks
	PluginActionHooks
}

type PluginHooks interface {
	GetInfo() *PluginInfo
	GetDBInfo() model.TcPlugin
	SetDBInfo(*model.TcPlugin) error
	Switch() bool
	GetSwitch() bool
	CheckActive() bool
	SetActive(bool) bool
	GetEndpoints() []PluginEndpointStruct
}

type PluginActionHooks interface {
	Install() error
	Action() //error
	Delete() error
	Upgrade() error
	RemoveAccount(string, int32, *gorm.DB) error
	ExportAccount(int32, *gorm.DB) (map[string]any, error)
	ImportAccount(int32, map[int32]int32, map[string]json.RawMessage, *gorm.DB) error

	// for future
	Report(int32, *gorm.DB) (string, error)
	Reset(int32, int32, int32) error
}

func (pluginInfo *PluginInfo) GetInfo() *PluginInfo {
	return pluginInfo
}

func (pluginInfo *PluginInfo) GetDBInfo() model.TcPlugin {
	return pluginInfo.Info
}

func (pluginInfo *PluginInfo) SetDBInfo(info *model.TcPlugin) error {
	pluginInfo.Mutex.Lock()
	defer pluginInfo.Mutex.Unlock()
	pluginInfo.Info = *info
	return nil
}

func (pluginInfo *PluginInfo) Switch() bool {
	pluginInfo.Mutex.Lock()
	defer pluginInfo.Mutex.Unlock()
	if pluginInfo.Info.Status == 0 {
		pluginInfo.Info.Status = 1
	} else {
		pluginInfo.Info.Status = 0
	}
	_function.GormDB.W.Model(&model.TcPlugin{}).Where("name = ?", pluginInfo.Name).Update("status", pluginInfo.Info.Status)
	return _function.TinyIntToBool(pluginInfo.Info.Status)
}

func (pluginInfo *PluginInfo) GetSwitch() bool {
	return _function.TinyIntToBool(pluginInfo.Info.Status)
}

func (pluginInfo *PluginInfo) CheckActive() bool {
	if pluginInfo.Active {
		return false
	}
	pluginInfo.Active = true
	return true
}

func (pluginInfo *PluginInfo) SetActive(v bool) bool {
	pluginInfo.Active = v
	return v
}

func (pluginInfo *PluginInfo) GetEndpoints() []PluginEndpointStruct {
	return pluginInfo.Endpoints
}

var firstInit = true

func InitPluginList() {
	defer func() { firstInit = false }()
	var pluginListDB []*model.TcPlugin
	// get plugin list

	pluginNameList := []string{}
	pluginNameSet := make(map[string]bool, len(PluginList))
	for name := range PluginList {
		pluginNameList = append(pluginNameList, name)
		pluginNameSet[name] = true
	}

	_function.GormDB.R.Where("name in ?", pluginNameList).Find(&pluginListDB)

	for _, pluginStatus := range pluginListDB {
		delete(pluginNameSet, pluginStatus.Name)
		PluginList[pluginStatus.Name].SetDBInfo(pluginStatus)

		// sync option
		for option, optionValue := range PluginList[pluginStatus.Name].GetInfo().Options {
			if optionValue != "" && _function.GetOption(option) == "" {
				slog.Info("plugin.option.sync", option, optionValue)
				_function.SetOption(option, optionValue)
			}
		}

		// option validator
		for optionKey, optionValidator := range PluginList[pluginStatus.Name].GetInfo().SettingOptions {
			PluginOptionValidatorMap.Store(optionKey, optionValidator.Validate, -1)
		}
	}
	for key := range pluginNameSet {
		delete(pluginNameSet, key)
		PluginList[key].SetDBInfo(&model.TcPlugin{
			Name:    key,
			Status:  0,
			Ver:     "-1",
			Options: "",
		})
	}

	// upgrade
	if firstInit {
		for _, plugin := range PluginList {
			newVersion := plugin.GetInfo()
			oldVersion := plugin.GetDBInfo()

			if oldVersion.Ver != "-1" && _function.NewerSemver(oldVersion.Ver, newVersion.Version) != oldVersion.Ver {
				slog.Debug("upgrade plugin", "name", newVersion.Name, "cur", oldVersion.Ver, "new", newVersion.Version)
				if err := plugin.Upgrade(); err != nil {
					slog.Error("upgrade plugin failed", "name", newVersion.Name, "cur", oldVersion.Ver, "new", newVersion.Version, "error", err)
					continue
				}

				slog.Info("upgrade plugin success", "name", newVersion.Name, "cur", oldVersion.Ver, "new", newVersion.Version)
				UpdatePluginInfo(newVersion.Name, newVersion.Version, oldVersion.Status != 0, "")
			} else if oldVersion.Ver == "-1" && newVersion.Core {
				plugin.Install()
				plugin.Switch()
			}
		}
	}
}

func UpdatePluginInfo(name string, version string, status bool, options string) error {
	// db
	dbStatus := &model.TcPlugin{
		Name:    name,
		Ver:     version,
		Status:  _function.BoolToTinyInt(status),
		Options: options,
	}
	err := _function.GormDB.W.Model(&model.TcPlugin{}).Clauses(clause.OnConflict{UpdateAll: true}).Create(dbStatus).Error

	if err != nil {
		return err
	}

	// memory cache
	PluginList[name].SetDBInfo(dbStatus)

	// option validator
	for optionKey, optionValidator := range PluginList[name].GetInfo().SettingOptions {
		PluginOptionValidatorMap.Store(optionKey, optionValidator.Validate, -1)
	}
	// AddToSettingsFilter()

	return err
}

func DeletePluginInfo(name string) error {
	// memory cache
	PluginList[name].SetDBInfo(&model.TcPlugin{
		Name:    name,
		Status:  0,
		Ver:     "-1",
		Options: "",
	})

	// option validator
	for optionKey := range PluginList[name].GetInfo().SettingOptions {
		PluginOptionValidatorMap.Delete(optionKey)
	}
	// AddToSettingsFilter()

	return _function.GormDB.W.Where("name = ?", name).Delete(&model.TcPlugin{}).Error
}

// func AddToSettingsFilter() {
// 	_function.SettingsFilter = append(append([]string(nil), _function.SettingsKeys...), PluginOptionValidatorMap.KV.Keys()...)
// }

func DeleteAccount(_type string, id int32, tx *gorm.DB) error {
	for _, p := range PluginList {
		if p.GetDBInfo().Ver != "-1" {
			if err := p.RemoveAccount(_type, id, tx); err != nil {
				return err
			}
		}
	}
	return nil
}

func BatchPluginQuery(originalQuery *gorm.DB, limit, rate int, selectedKeys []string, target any) error {
	tx := _function.GormDB.R.Table(
		"(?) as filtered_tasks",
		originalQuery.Select("*", "ROW_NUMBER() OVER (PARTITION BY pid ORDER BY id) AS rn"),
	)

	totalLimit := limit * rate
	if limit >= 0 {
		tx = tx.Where("rn <= ?", limit)
	} else {
		totalLimit = -1
	}

	return _function.GormDB.R.Table(
		"(?) as tasks", tx,
	).Select(selectedKeys).Limit(totalLimit).Scan(target).Error
}

func AllowedRoleUIDQuery() *gorm.DB {
	return _function.GormDB.R.Model(&model.TcUser{}).
		Select("id").
		Where("role IN (?)", _function.NormalRoleList)
}
