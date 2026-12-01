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


  test('query options and response table are bound to request', () async {
    final requests = <(String, Object?)>[];
    Object? response = <String, Object?>{'table': 'notes'};
    final client = FlutterDatabaseClient((operation, payload) async {
      requests.add((operation, payload));
      return response;
    });
    final order = [{'column': 'score', 'direction': 'desc'}];
    final filters = <Map<String, Object?>>[{'column': 'score', 'operator': 'eq', 'value': '9007199254740993'}];
    final public = client.publicTable('notes');
    final user = client.userTable('notes');
    await public.get('record', columns: ['id', 'score']);
    await user.list(columns: ['score'], filters: filters, orderBy: order, limit: 2, after: 'opaque-cursor');
    await public.list();
    expect(requests.map((request) => request.$1), [
      'database.published.public.get', 'database.published.user.list', 'database.published.public.list',
    ]);
    expect(requests.map((request) => request.$2), [
      {'table': 'notes', 'id': 'record', 'columns': ['id', 'score']},
      {'table': 'notes', 'columns': ['score'], 'filters': filters, 'order_by': order, 'limit': 2, 'after': 'opaque-cursor'},
      {'table': 'notes'},
    ]);
    for (final invalid in ['', 'bad-name', 'notes\n', '_brain_hidden', List.filled(64, 'a').join()]) {
      expect(() => client.publicTable(invalid), throwsArgumentError);
    }
    expect(requests.length, 3);
    for (final invalid in <Object?>[
      <String, Object?>{'table': 'other'}, <String, Object?>{}, <String, Object?>{'table': 123},
      <String, Object?>{'table': null}, null, [],
    ]) {
      response = invalid;
      await expectLater(public.get('record'), throwsStateError);
      await expectLater(user.list(), throwsStateError);
      await expectLater(user.insert({'score': '1'}, 'retry'), throwsStateError);
      await expectLater(user.openWatch(), throwsStateError);
    }
  });
}
