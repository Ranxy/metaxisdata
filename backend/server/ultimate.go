package server

import (
	// Drivers.
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/clickhouse"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/hive"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/mssql"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/mysql"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/pg"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/starrocks"

	// Schema.
	_ "github.com/Ranxy/metaxisdata/backend/plugin/schema/mssql"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/schema/mysql"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/schema/pg"
)
