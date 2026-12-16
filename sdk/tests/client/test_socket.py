import asyncio
from unittest.mock import AsyncMock, Mock

import anyio
import anyio.lowlevel
import grpc
import pytest
from anyio.abc import SocketAttribute

from dagger import socket
from dagger.client._core import Context
from dagger.client._reverse import ReverseServer, _copy
from dagger.client._session import (
    BaseConnection,
    ClientSession,
    ConnectParams,
    SingleConnection,
)
from dagger.client.gen import Client, Socket
from dagger.client.stream_pb2 import ConnectionData, Listening
from dagger.client.stream_pb2_grpc import (
    SocketListenerServicer,
    SocketServicer,
    SocketStub,
    add_SocketListenerServicer_to_server,
    add_SocketServicer_to_server,
)

pytestmark = pytest.mark.anyio


class _Server(SocketServicer):
    async def Connect(self, requests, context):  # noqa: N802
        headers = dict(context.invocation_metadata())
        if headers.get("authorization") != "Basic dGVzdDo=":
            await context.abort(grpc.StatusCode.UNAUTHENTICATED, "invalid token")
        target = headers["dagger-object-id"]
        if target == "reject":
            await context.abort(grpc.StatusCode.UNAVAILABLE, "refused")
        if target == "wait":
            await anyio.sleep_forever()
        await context.send_initial_metadata((("dagger-socket-connected", "true"),))
        if target == "abort":
            yield ConnectionData(data=b"partial")
            await context.abort(grpc.StatusCode.ABORTED, "process failed")
        if target == "stall":
            await anyio.sleep_forever()
        if target == "half":
            yield ConnectionData(close_write=True)
            self.reply = b"".join([message.data async for message in requests])
            return
        async for message in requests:
            yield message
        yield ConnectionData(close_write=True)


@pytest.fixture
async def session(monkeypatch: pytest.MonkeyPatch):
    service = _Server()
    server = grpc.aio.server()
    add_SocketServicer_to_server(service, server)
    port = server.add_insecure_port("127.0.0.1:0")
    await server.start()
    connection = SingleConnection(ConnectParams(port=port, session_token="test"))

    def target(name: str):
        sock = Socket(Context(conn=connection))
        monkeypatch.setattr(sock, "id", AsyncMock(return_value=name))
        return sock

    try:
        with anyio.fail_after(10):
            yield target, service
    finally:
        await connection.close()
        await server.stop(0)


class _ListenerSession:
    def __init__(self):
        self.created = 0
        self.reverse_server = AsyncMock()

    async def execute(self, query: str):
        if "socketListener" in query:
            self.created += 1
            await anyio.lowlevel.checkpoint()
            return {"socketListener": f"listener-{self.created}"}
        assert 'node(id: "listener-1")' in query
        if "socket {" in query:
            return {"node": {"socket": {"id": "socket-1"}}}
        return {"node": {"id": "listener-1"}}

    async def close(self):
        pass


class _ListenerConnection(BaseConnection):
    def __init__(self):
        self.session = _ListenerSession()  # type: ignore[assignment]


async def test_listener_identity():
    conn = _ListenerConnection()
    client = Client(Context(conn=conn))
    listener = await client.socket_listener()
    assert conn.session.created == 1
    sock = listener.socket()
    ids = await asyncio.gather(sock.id(), listener.id(), listener.socket().id())
    assert ids == ["socket-1", "listener-1", "socket-1"]
    await socket.listen(listener)
    conn.session.reverse_server.listen.assert_awaited_once_with(
        conn.session, "listener-1"
    )
    assert conn.session.created == 1

    await client.socket_listener()
    assert conn.session.created == 2


async def test_listen_takes_only_a_listener():
    sock = Socket(Context(conn=_ListenerConnection()))
    with pytest.raises(TypeError, match="Expected a SocketListener"):
        await socket.listen(sock)


async def test_half_close(session):
    target, server = session
    async with await socket.dial(target("half")) as stream:
        with pytest.raises(anyio.EndOfStream):
            await stream.receive()
        await stream.send(b"reply")
        await stream.send_eof()
    assert server.reply == b"reply"


async def test_dial_after_reconnect(session):
    target, _ = session
    sock = target("echo")
    connection = sock._ctx.conn
    servers = []
    for _ in range(2):
        await connection.connect()
        servers.append(connection.session.reverse_server)
        async with await socket.dial(sock) as stream:
            await stream.send(b"again")
            await stream.send_eof()
            assert await stream.receive() == b"again"
        await connection.close()
    assert servers[0] is not servers[1]


async def test_status(session):
    target, _ = session
    with pytest.raises(socket.SocketError, match="refused") as err:
        await socket.dial(target("reject"))
    assert err.value.code == grpc.StatusCode.UNAVAILABLE
    async with await socket.dial(target("abort")) as stream:
        assert await stream.receive() == b"partial"
        with pytest.raises(socket.SocketError, match="process failed") as err:
            await stream.receive()
        assert err.value.code == grpc.StatusCode.ABORTED


async def test_cancel_dial(session):
    target, _ = session
    with anyio.move_on_after(0.1) as scope:
        await socket.dial(target("wait"))
    assert scope.cancelled_caught
    async with await socket.dial(target("echo")) as stream:
        await stream.send(b"still active")
        assert await stream.receive() == b"still active"


async def test_backpressure(session):
    target, _ = session
    async with (
        await socket.dial(target("stall")) as slow,
        anyio.create_task_group() as tg,
    ):
        sent = anyio.Event()

        async def write():
            await slow.send(b"x" * (16 << 20))
            sent.set()

        tg.start_soon(write)
        with anyio.move_on_after(0.25):
            await sent.wait()
        assert not sent.is_set()
        async with await socket.dial(target("echo")) as fast:
            await fast.send(b"hello")
            await fast.send_eof()
            assert await fast.receive(2) == b"he"
            assert await fast.receive() == b"llo"
            with pytest.raises(anyio.EndOfStream):
                await fast.receive()
        tg.cancel_scope.cancel()


@pytest.mark.parametrize("stop", ["cancel", "close"])
async def test_forward(session, stop):
    target, _ = session
    listener = await anyio.create_tcp_listener(local_host="127.0.0.1")
    port = listener.extra(SocketAttribute.local_port)
    async with await anyio.connect_tcp("127.0.0.1", port) as first:
        async with anyio.create_task_group() as tg:
            tg.start_soon(socket.forward, listener, target("echo"))
            await first.send(b"a")
            assert await first.receive() == b"a"
            async with await anyio.connect_tcp("127.0.0.1", port) as second:
                await second.send(b"b")
                await second.send_eof()
                assert await second.receive() == b"b"
                with pytest.raises(anyio.EndOfStream):
                    await second.receive()
            if stop == "cancel":
                tg.cancel_scope.cancel()
            else:
                await listener.aclose()
        with pytest.raises(anyio.EndOfStream):
            await first.receive()


class _Registrations(SocketListenerServicer):
    async def Listen(self, requests, context):  # noqa: N802
        request = await anext(aiter(requests))
        assert (request.listener_id, request.server_id) == ("app", "server-1")
        yield Listening()
        async for _ in requests:
            pass


async def test_reverse_server():
    upgraded = asyncio.get_running_loop().create_future()

    async def upgrade(reader, writer):
        request = await reader.readuntil(b"\r\n\r\n")
        assert b"Upgrade: dagger-socket-v1\r\n" in request
        writer.write(
            b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: dagger-socket-v1\r\n"
            b"Dagger-Socket-Server: server-1\r\n\r\n"
        )
        assert await reader.readexactly(1) == b"\x00"
        upgraded.set_result((reader, writer))

    async def bridge(reader, writer):
        engine_reader, engine_writer = await upgraded
        await asyncio.gather(_copy(reader, engine_writer), _copy(engine_reader, writer))

    registrations = grpc.aio.server()
    add_SocketListenerServicer_to_server(_Registrations(), registrations)
    session_port = registrations.add_insecure_port("127.0.0.1:0")
    await registrations.start()
    upgrades = await asyncio.start_server(upgrade, "127.0.0.1", 0)
    bridges = await asyncio.start_server(bridge, "127.0.0.1", 0)
    reverse = ReverseServer(
        ConnectParams(port=upgrades.sockets[0].getsockname()[1], session_token="t")
    )
    session = ClientSession(ConnectParams(port=session_port, session_token="t"))
    engine = grpc.aio.insecure_channel(
        f"127.0.0.1:{bridges.sockets[0].getsockname()[1]}"
    )
    try:
        with anyio.fail_after(10):
            async with await reverse.listen(session, "app") as server:
                call = SocketStub(engine).Connect(
                    metadata=(("dagger-object-id", "app"),)
                )
                async with await server.accept() as conn:
                    await call.write(ConnectionData(data=b"ping"))
                    assert await conn.receive() == b"ping"
                    await conn.send(b"pong")
                    assert (await call.read()).data == b"pong"
                call.cancel()
    finally:
        await engine.close()
        await reverse.aclose()
        await session.close()
        upgrades.close()
        bridges.close()
        await registrations.stop(0)


async def test_auth_dispatch():
    from dagger.client._reverse import SocketServer
    from dagger.client.git_auth_pb2 import GitCredentialRequest
    from dagger.client.registry_auth_pb2 import RegistryCredentialRequest

    server = ReverseServer(ConnectParams(port=1, session_token="test"))
    context = Mock()
    context.abort = AsyncMock(side_effect=RuntimeError("denied"))
    context.invocation_metadata.return_value = (("dagger-object-id", "app"),)
    git = AsyncMock(return_value=("app", "token"))
    registry = AsyncMock(return_value=("user", "password"))
    async with (
        SocketServer(server, "app", Mock(), "git", git),
        SocketServer(server, "registry", Mock(), "registry", registry),
    ):
        req = GitCredentialRequest(url="https://git.example/org/repo")
        result = await server.GetGitCredential(req, context)
        git.assert_awaited_once_with(req.url)
        assert result.password == "token"
        reg = RegistryCredentialRequest(
            host="example.org", repository="image", push=True
        )
        with pytest.raises(RuntimeError, match="denied"):
            await server.GetRegistryCredential(reg, context)
        registry.assert_not_called()
        context.invocation_metadata.return_value = (("dagger-object-id", "registry"),)
        result = await server.GetRegistryCredential(reg, context)
        registry.assert_awaited_once_with("example.org", "image", True)
        assert result.username == "user"
        registry.side_effect = ValueError("sensitive failure")
        with pytest.raises(RuntimeError, match="denied"):
            await server.GetRegistryCredential(reg, context)
        context.abort.assert_awaited_with(
            grpc.StatusCode.PERMISSION_DENIED, "credential lookup failed"
        )
