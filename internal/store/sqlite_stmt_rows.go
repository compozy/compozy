package store

import (
	"database/sql/driver"
	"io"
	"reflect"
)

type cachedSQLiteRows struct {
	rows   driver.Rows
	cache  *stmtCacheConn
	entry  *cachedStmtEntry
	timing statementTiming
}

var (
	_ driver.Rows                           = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeLength           = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeNullable         = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypePrecisionScale   = (*cachedSQLiteRows)(nil)
	_ driver.RowsColumnTypeScanType         = (*cachedSQLiteRows)(nil)
	_ driver.RowsNextResultSet              = (*cachedSQLiteRows)(nil)
)

func (r *cachedSQLiteRows) Columns() []string { return r.rows.Columns() }

func (r *cachedSQLiteRows) Next(dest []driver.Value) error {
	err := r.rows.Next(dest)
	r.cache.publish()
	return err
}

func (c *stmtCacheConn) queryRows(
	timing statementTiming, entry *cachedStmtEntry, rows driver.Rows, err error,
) (driver.Rows, error) {
	c.publish()
	if err != nil {
		if entry != nil {
			c.release(entry, true)
		}
		c.finishStatement(timing, true)
		return nil, err
	}
	// database/sql serializes driver calls. Nested reads need a separate wrapper until the outer rows close.
	result := &c.rows
	if result.rows != nil {
		result = new(cachedSQLiteRows)
	}
	*result = cachedSQLiteRows{rows: rows, cache: c, entry: entry, timing: timing}
	return result, nil
}

func (r *cachedSQLiteRows) Close() error {
	if r.rows == nil {
		return nil
	}
	err := r.rows.Close()
	if r.entry != nil {
		r.cache.release(r.entry, err != nil)
	}
	cache, timing := r.cache, r.timing
	*r = cachedSQLiteRows{}
	cache.finishStatement(timing, true)
	return err
}

func (r *cachedSQLiteRows) ColumnTypeDatabaseTypeName(index int) string {
	if typed, ok := r.rows.(driver.RowsColumnTypeDatabaseTypeName); ok {
		return typed.ColumnTypeDatabaseTypeName(index)
	}
	return ""
}

func (r *cachedSQLiteRows) ColumnTypeLength(index int) (int64, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypeLength); ok {
		return typed.ColumnTypeLength(index)
	}
	return 0, false
}

func (r *cachedSQLiteRows) ColumnTypeNullable(index int) (bool, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypeNullable); ok {
		return typed.ColumnTypeNullable(index)
	}
	return false, false
}

func (r *cachedSQLiteRows) ColumnTypePrecisionScale(index int) (int64, int64, bool) {
	if typed, ok := r.rows.(driver.RowsColumnTypePrecisionScale); ok {
		return typed.ColumnTypePrecisionScale(index)
	}
	return 0, 0, false
}

func (r *cachedSQLiteRows) ColumnTypeScanType(index int) reflect.Type {
	if typed, ok := r.rows.(driver.RowsColumnTypeScanType); ok {
		return typed.ColumnTypeScanType(index)
	}
	return reflect.TypeFor[any]()
}

func (r *cachedSQLiteRows) HasNextResultSet() bool {
	if typed, ok := r.rows.(driver.RowsNextResultSet); ok {
		return typed.HasNextResultSet()
	}
	return false
}

func (r *cachedSQLiteRows) NextResultSet() error {
	if typed, ok := r.rows.(driver.RowsNextResultSet); ok {
		defer r.cache.publish()
		return typed.NextResultSet()
	}
	return io.EOF
}
