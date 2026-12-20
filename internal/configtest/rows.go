// Package configtest 从同级配置仓库读取正式 TSV，供 Game 和 Battle 的本地集成测试使用。
package configtest

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Rows 根据配置类型名称和 TSV 的 Go 字段行读取服务端表，不连接配置数据库。
func Rows[T any](t *testing.T, dir string) []*T {
	t.Helper()
	name := reflect.TypeFor[T]().Name() + ".tsv"
	file, err := os.Open(filepath.Join(dir, name))
	if os.IsNotExist(err) {
		if _, dirErr := os.Stat(dir); os.IsNotExist(dirErr) {
			t.Skip("单仓检出，缺少同级 glconf 配置仓库")
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 4 {
		t.Fatalf("%s 表头无效: %v", name, err)
	}
	var out []*T
	for _, row := range rows[4:] {
		if len(row) == 0 || len(row[0]) == 0 || row[0][0] < '0' || row[0][0] > '9' {
			continue
		}
		var cfg T
		for i, key := range rows[3] {
			field := reflect.ValueOf(&cfg).Elem().FieldByName(key)
			if !field.IsValid() {
				continue
			}
			if i >= len(row) {
				t.Fatalf("%s %s 缺少列 %s", name, row[0], key)
			}
			if field.Kind() == reflect.String {
				field.SetString(row[i])
				continue
			}
			if err := json.Unmarshal([]byte(row[i]), field.Addr().Interface()); err != nil {
				t.Fatalf("%s %s.%s: %v", name, row[0], key, err)
			}
		}
		out = append(out, &cfg)
	}
	return out
}
