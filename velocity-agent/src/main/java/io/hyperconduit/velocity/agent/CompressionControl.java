package io.hyperconduit.velocity.agent;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketAddress;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;

final class CompressionControl {
    private static final byte[] DOMAIN = "HyperConduit Velocity registration v1\n".getBytes(StandardCharsets.US_ASCII);
    private static final int MAX_PENDING = 4096;
    private static final long TTL = TimeUnit.SECONDS.toNanos(30);

    private final ServerSocket listener = new ServerSocket(0, 32, InetAddress.getByAddress(new byte[]{127, 0, 0, 1}));
    private final Map<Bridge, Long> pending = new HashMap<>();
    private final SecureRandom random = new SecureRandom();
    private final Semaphore slots = new Semaphore(32);
    private final SecretKeySpec key;

    CompressionControl(byte[] key) throws IOException {
        this.key = new SecretKeySpec(key, "HmacSHA256");
        Thread.ofVirtual().name("hyperconduit-velocity-control").start(this::accept);
    }

    int port() {
        return listener.getLocalPort();
    }

    private void accept() {
        try {
            while (true) {
                Socket socket = listener.accept();
                if (!slots.tryAcquire()) {
                    socket.close();
                    continue;
                }
                Thread.startVirtualThread(() -> {
                    try (socket) {
                        register(socket);
                    } catch (IOException | GeneralSecurityException ignored) {
                        // An incomplete request does not establish a bridge registration.
                    } finally {
                        slots.release();
                    }
                });
            }
        } catch (IOException failure) {
            System.err.println("[HyperConduit] Velocity 压缩登记通道已停止；新连接保留原版 Zlib 设置。");
        }
    }

    private void register(Socket socket) throws IOException, GeneralSecurityException {
        socket.setSoTimeout(500);
        byte[] challenge = new byte[16];
        random.nextBytes(challenge);
        socket.getOutputStream().write(challenge);
        byte[] request = socket.getInputStream().readNBytes(68);
        if (request.length != 68) return;
        Mac mac = Mac.getInstance("HmacSHA256");
        mac.init(key);
        mac.update(DOMAIN);
        mac.update(challenge);
        mac.update(request, 0, 36);
        if (!MessageDigest.isEqual(mac.doFinal(), java.util.Arrays.copyOfRange(request, 36, 68))) return;
        ByteBuffer endpoints = ByteBuffer.wrap(request, 0, 36);
        Bridge bridge = new Bridge(readEndpoint(endpoints), readEndpoint(endpoints));
        if (!loopback(bridge.sender()) || !loopback(bridge.target())) return;
        socket.getOutputStream().write(remember(bridge) ? 1 : 0);
    }

    private static InetSocketAddress readEndpoint(ByteBuffer bytes) throws IOException {
        byte[] address = new byte[16];
        bytes.get(address);
        return new InetSocketAddress(InetAddress.getByAddress(address), Short.toUnsignedInt(bytes.getShort()));
    }

    private synchronized boolean remember(Bridge bridge) {
        long now = System.nanoTime();
        pending.values().removeIf(expiry -> expiry - now <= 0);
        if (pending.size() >= MAX_PENDING) return false;
        pending.put(bridge, now + TTL);
        return true;
    }

    synchronized boolean consume(SocketAddress sender, SocketAddress target) {
        if (!(sender instanceof InetSocketAddress remote) || !(target instanceof InetSocketAddress local)
                || !loopback(remote) || !loopback(local)) return false;
        Long expiry = pending.remove(new Bridge(remote, local));
        return expiry != null && expiry - System.nanoTime() > 0;
    }

    private static boolean loopback(InetSocketAddress address) {
        return address.getPort() != 0 && address.getAddress() != null && address.getAddress().isLoopbackAddress();
    }

    private record Bridge(InetSocketAddress sender, InetSocketAddress target) {}
}
