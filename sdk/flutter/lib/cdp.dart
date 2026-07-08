import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';
import 'package:uuid/uuid.dart';

/// Cdp is the Flutter ingestion client. It persists an anonymous id, batches
/// tracked events, and flushes them to the CDP gateway. See sdk/SPEC.md.
///
/// NOTE: written to the SDK spec; not yet compiled against the Flutter
/// toolchain in this repo's CI (no Dart/Flutter available here).
class Cdp {
  final String _writeKey;
  final String _endpoint;
  final int _batchSize;
  final int _maxQueue;
  final SharedPreferences _prefs;
  final _uuid = const Uuid();
  final List<Map<String, dynamic>> _queue = [];
  Timer? _timer;

  Cdp._(this._writeKey, this._endpoint, this._batchSize, this._maxQueue,
      this._prefs, int flushIntervalMs) {
    _timer = Timer.periodic(Duration(milliseconds: flushIntervalMs), (_) => flush());
  }

  /// Initialize the client. [endpoint] is the gateway base URL.
  static Future<Cdp> init({
    required String writeKey,
    required String endpoint,
    int batchSize = 20,
    int maxQueue = 1000,
    int flushIntervalMs = 5000,
  }) async {
    assert(writeKey.isNotEmpty, 'cdp: writeKey is required');
    final prefs = await SharedPreferences.getInstance();
    if (prefs.getString('cdp.anonymousId') == null) {
      await prefs.setString('cdp.anonymousId', const Uuid().v4());
    }
    final base = endpoint.endsWith('/') ? endpoint.substring(0, endpoint.length - 1) : endpoint;
    return Cdp._(writeKey, base, batchSize, maxQueue, prefs, flushIntervalMs);
  }

  String get _anonymousId => _prefs.getString('cdp.anonymousId') ?? '';
  String? get _userId => _prefs.getString('cdp.userId');

  /// Record a behavioral event.
  void track(String name, [Map<String, dynamic>? properties]) {
    if (name.isEmpty) return;
    final event = <String, dynamic>{
      'eventId': _uuid.v4(),
      'name': name,
      'anonymousId': _anonymousId,
      'occurredAt': DateTime.now().toUtc().toIso8601String(),
    };
    if (_userId != null) event['userId'] = _userId;
    if (properties != null) event['properties'] = properties;
    _queue.add(event);
    while (_queue.length > _maxQueue) {
      _queue.removeAt(0); // drop oldest
    }
    if (_queue.length >= _batchSize) flush();
  }

  /// Link a user and set traits; persists userId for subsequent events.
  Future<void> identify(String userId, [Map<String, dynamic>? traits]) async {
    if (userId.isEmpty) return;
    await _prefs.setString('cdp.userId', userId);
    final body = <String, dynamic>{'anonymousId': _anonymousId, 'userId': userId};
    if (traits != null) body['traits'] = traits;
    await _post('Identify', body);
  }

  /// Clear the identified user (e.g. on logout).
  Future<void> reset() => _prefs.remove('cdp.userId');

  /// Send all queued events now.
  Future<void> flush() async {
    if (_queue.isEmpty) return;
    final batch = _queue.take(_batchSize).toList();
    _queue.removeRange(0, batch.length);
    final ok = await _post('Batch', {'events': batch});
    if (!ok) _queue.insertAll(0, batch); // re-queue on failure
  }

  Future<bool> _post(String method, Map<String, dynamic> body) async {
    try {
      final res = await http.post(
        Uri.parse('$_endpoint/cdp.ingest.v1.IngestService/$method'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $_writeKey',
        },
        body: jsonEncode(body),
      );
      return res.statusCode >= 200 && res.statusCode < 300;
    } catch (_) {
      return false; // never throw into the host app
    }
  }
}
