import 'package:brain_flutter_client/database_client.dart';
import 'package:brain_flutter_client/native_transport.dart';
import 'package:brain_flutter_client/web_transport.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('native database requests preserve audience, scope and exact numbers', () async {
    final operations = <String>[];
    final payloads = <Object?>[];
    final transport = NativeTransport((operation, projectId, payload) async {
      expect(projectId, 'dev');
      operations.add(operation);
      payloads.add(payload);
      return <String, Object?>{'table': 'notes'};
    }, 'dev');
    final client = FlutterDatabaseClient(transport.send);
    final public = client.publicTable('notes');
    final user = client.userTable('notes');
    await public.list(columns: ['id'], filters: [{'column': 'name', 'operator': 'eq', 'value': 'a'}], after: 'cursor');
    await user.get('record');
    await user.insert({'score': '12345678901234567890.123'}, 'retry');
    await user.update('record', '9007199254740993', {'name': 'b'}, 'retry2');
    await user.delete('record', '9007199254740994', 'retry3');
    expect(operations, [
      'database.published.public.list',
      'database.published.user.get',
      'database.published.user.insert',
      'database.published.user.update',
      'database.published.user.delete',
    ]);
    expect(payloads[3], {'table': 'notes', 'id': 'record', 'version': '9007199254740993', 'fields': {'name': 'b'}, 'idempotency_key': 'retry2'});
    expect(() => client.publicTable('_brain_outbox'), throwsArgumentError);
    expect(() => client.publicTable('notes\n'), throwsArgumentError);
  });

  test('web database requests use the bound transport and reject invalid responses', () async {
    final transport = WebTransport((operation, projectId, payload, headers) async {
      expect(operation, 'database.published.public.get');
      expect(projectId, 'dev');
      expect(payload, {'table': 'notes', 'id': 'record', 'columns': ['id']});
      expect(headers['content-type'], 'application/json');
      return <String, Object?>{'table': 'different'};
    }, 'dev');
    final client = FlutterDatabaseClient(transport.send);
    await expectLater(client.publicTable('notes').get('record', columns: ['id']), throwsStateError);
  });

  test('watch retries preserve the explicitly acknowledged revision', () async {
    final operations = <String>[];
    final payloads = <Object?>[];
    final ticket = List.filled(32, 'a').join();
    final revision = List.filled(32, 'b').join();
    final client = FlutterDatabaseClient((operation, payload) async {
      operations.add(operation);
      payloads.add(payload);
      return <String, Object?>{'table': 'notes', 'ticket': ticket, 'revision': revision};
    });
    final table = client.userTable('notes');
    await table.openWatch();
    await table.pollWatch(ticket, revision);
    await table.pollWatch(ticket, revision);
    await table.closeWatch(ticket);
    expect(operations, [
      'database.published.user.watch.open',
      'database.published.user.watch.poll',
      'database.published.user.watch.poll',
      'database.published.user.watch.close',
    ]);
    expect(payloads, [
      {'table': 'notes'},
      {'table': 'notes', 'ticket': ticket, 'after': revision},
      {'table': 'notes', 'ticket': ticket, 'after': revision},
      {'table': 'notes', 'ticket': ticket},
    ]);
  });

  test('published list preserves ordering, limit and omitted optional fields', () async {
    final operations = <String>[];
    final payloads = <Object?>[];
    final client = FlutterDatabaseClient((operation, payload) async {
      operations.add(operation);
      payloads.add(payload);
      return <String, Object?>{'table': 'notes', 'rows': []};
    });
    final table = client.publicTable('notes');
    final order = [{'column': 'id', 'direction': 'desc'}];
    expect(await table.list(), {'table': 'notes', 'rows': []});
    await table.list(columns: ['id'], filters: [{'column': 'id', 'operator': 'eq', 'value': 'record'}], orderBy: order, limit: 10, after: 'cursor');
    expect(operations, ['database.published.public.list', 'database.published.public.list']);
    expect(payloads, [
      {'table': 'notes'},
      {'table': 'notes', 'columns': ['id'], 'filters': [{'column': 'id', 'operator': 'eq', 'value': 'record'}], 'order_by': order, 'limit': 10, 'after': 'cursor'},
    ]);
    for (final invalid in ['', '1notes', 'notes/path', List.filled(64, 'a').join()]) {
      expect(() => client.publicTable(invalid), throwsArgumentError);
      expect(() => client.userTable(invalid), throwsArgumentError);
    }
    client.publicTable('_${List.filled(62, 'a').join()}');
    expect(operations.length, 2);
  });

  test('published read rejects a non-map response', () async {
    final client = FlutterDatabaseClient((_, _) async => 'invalid');
    await expectLater(client.userTable('notes').get('record'), throwsStateError);
  });

}
