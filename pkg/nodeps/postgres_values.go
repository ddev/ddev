package nodeps

// PostgresDefaultVersion is the PostgreSQL version `ddev config` offers first,
// and the one tests use when the version doesn't matter
const PostgresDefaultVersion = Postgres18

// ValidPostgresVersions is the versions of PostgreSQL that are valid
var ValidPostgresVersions = map[string]bool{
	Postgres19: true,
	Postgres18: true,
	Postgres17: true,
	Postgres16: true,
	Postgres15: true,
	Postgres14: true,
	Postgres13: true,
	Postgres12: true,
	Postgres11: true,
	Postgres10: true,
	Postgres9:  true,
}

// PostgreSQL Versions
const (
	Postgres19 = "19"
	Postgres18 = "18"
	Postgres17 = "17"
	Postgres16 = "16"
	Postgres15 = "15"
	Postgres14 = "14"
	Postgres13 = "13"
	Postgres12 = "12"
	Postgres11 = "11"
	Postgres10 = "10"
	Postgres9  = "9"
)

// PostgresConfigDir is in-container location of PostgreSQL config
const PostgresConfigDir = "/etc/postgresql"
