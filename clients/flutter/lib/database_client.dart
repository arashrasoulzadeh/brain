typedef DatabaseRequest = Future<Object?> Function(String operation, Object? payload);

/// Public and user operations use distinct routes. The bound transport is
/// responsible for project scope and the corresponding credential.
class FlutterDatabaseClient {
  FlutterDatabaseClient(this._transport);
  final DatabaseRequest _transport;

  PublishedDatabaseTable publicTable(String table) =>
      PublishedDatabaseTable._(table, 'public', _transport);

  UserDatabaseTable userTable(String table) =>
      UserDatabaseTable._(table, _transport);
}

class PublishedDatabaseTable {
  PublishedDatabaseTable._(this._table, this._audience, this._transport) {
    final match = RegExp(r'^[A-Za-z_][A-Za-z0-9_]{0,62}').firstMatch(_table);
    if (match == null || match.end != _table.length || _table.startsWith('_brain_')) {
      throw ArgumentError('invalid database table');
    }
  }

  final String _table;
  final String _audience;
  final DatabaseRequest _transport;

  Future<Map<String, Object?>> get(String id, {List<String>? columns}) =>
      _send('get', {'id': id, if (columns != null) 'columns': columns});

  Future<Map<String, Object?>> list({
    List<String>? columns,
    List<Map<String, Object?>>? filters,
    List<Map<String, String>>? orderBy,
    int? limit,
    String? after,
  }) =>
      _send('list', {
        if (columns != null) 'columns': columns,
        if (filters != null) 'filters': filters,
        if (orderBy != null) 'order_by': orderBy,
        if (limit != null) 'limit': limit,
        if (after != null) 'after': after,
      });

  Future<Map<String, Object?>> _send(String operation, Map<String, Object?> payload) async {
    final result = await _transport('database.published.$_audience.$operation', {
      'table': _table,
      ...payload,
    });
    if (result is! Map<String, Object?> || result['table'] != _table) {
      throw StateError('invalid database response');
    }
    return result;
  }
}

/// Versions, decimal and bigint values must be encoded as strings.
class UserDatabaseTable extends PublishedDatabaseTable {
  UserDatabaseTable._(String table, DatabaseRequest transport)
      : super._(table, 'user', transport);

  /// Open before fetching the initial snapshot. Pass the last successfully
  /// refreshed revision on each poll, including retries of lost responses.
  Future<Map<String, Object?>> openWatch() => _send('watch.open', {});

  Future<Map<String, Object?>> pollWatch(String ticket, String after) =>
      _send('watch.poll', {'ticket': ticket, 'after': after});

  Future<Map<String, Object?>> closeWatch(String ticket) =>
      _send('watch.close', {'ticket': ticket});

  Future<Map<String, Object?>> insert(Map<String, Object?> fields, String idempotencyKey) =>
      _send('insert', {'fields': fields, 'idempotency_key': idempotencyKey});

  Future<Map<String, Object?>> update(String id, String version,
      Map<String, Object?> fields, String idempotencyKey) =>
      _send('update', {'id': id, 'version': version, 'fields': fields, 'idempotency_key': idempotencyKey});

  Future<Map<String, Object?>> delete(String id, String version, String idempotencyKey) =>
      _send('delete', {'id': id, 'version': version, 'idempotency_key': idempotencyKey});
}
