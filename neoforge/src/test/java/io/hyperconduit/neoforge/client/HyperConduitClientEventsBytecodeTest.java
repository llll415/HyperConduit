package io.hyperconduit.neoforge.client;

import org.junit.jupiter.api.Test;
import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassVisitor;
import org.objectweb.asm.Handle;
import org.objectweb.asm.MethodVisitor;
import org.objectweb.asm.Opcodes;

import java.io.IOException;
import java.io.InputStream;
import java.util.HashSet;
import java.util.Set;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** Static bytecode check for the F3 status colors; it does not start a client. */
class HyperConduitClientEventsBytecodeTest {

    @Test
    void disabledStatusUsesReadableLightGray() throws IOException {
        Set<String> constants = stringConstants(
                "io/hyperconduit/neoforge/client/HyperConduitClientEvents");

        assertTrue(constants.contains("§e[未使用隧道]§r"), () -> "missing enabled status: " + constants);
        assertTrue(constants.contains("§7[已禁用]§r"), () -> "missing light gray status: " + constants);
        assertFalse(constants.contains("§8[已禁用]§r"), () -> "dark gray status still present: " + constants);
    }

    @Test
    void tunnelStatusIsSplitIntoTelemetryLines() throws IOException {
        Set<String> constants = stringConstants(
                "io/hyperconduit/neoforge/client/HyperConduitClientEvents");

        assertTrue(constants.contains("§b[HyperConduit]§r §a隧道已连接§r"),
                () -> "missing standalone tunnel header: " + constants);
        assertTrue(hasFragment(constants, "§f隧道压缩：§r"),
                () -> "missing compression line: " + constants);
        assertTrue(hasFragment(constants, "§f传输：§r"),
                () -> "missing transport line: " + constants);
        assertTrue(hasFragment(constants, "§f延迟：§r"),
                () -> "missing latency line: " + constants);
        assertTrue(hasFragment(constants, "§f压缩率：§r"),
                () -> "missing compression-ratio line: " + constants);
        assertTrue(hasFragment(constants, "§f编解码 P95：§r"),
                () -> "missing codec P95 line: " + constants);
        assertFalse(hasFragment(constants, "§7速率含 QUIC 重传与协议开销，非游戏有效载荷§r"),
                () -> "technical rate note still present: " + constants);
    }

    @Test
    void serverStatusIsGroupedAndCountsRemoteConnectionsOnly() throws IOException {
        Set<String> constants = stringConstants(
                "io/hyperconduit/neoforge/HyperConduitServerEvents");

        assertTrue(hasFragment(constants, "§a服务端§r"),
                () -> "missing server header: " + constants);
        assertTrue(hasFragment(constants, "§f策略：§r"),
                () -> "missing policy line: " + constants);
        assertTrue(hasFragment(constants, "§f连接：§r隧道 "),
                () -> "missing remote connection count: " + constants);
        assertTrue(hasFragment(constants, " | 原版 TCP "),
                () -> "missing vanilla TCP count: " + constants);
        assertTrue(hasFragment(constants, "§7  传输：§r"),
                () -> "missing indented tunnel transport line: " + constants);
        assertTrue(hasFragment(constants, "已省略 "),
                () -> "missing F3 omission hint: " + constants);
        assertFalse(hasFragment(constants, "本地 "),
                () -> "local host is still counted: " + constants);
        assertFalse(hasFragment(constants, "服务端配置（下次监听应用）"),
                () -> "apply-timing note still present: " + constants);
        assertFalse(hasFragment(constants, "含协议开销与重传"),
                () -> "server rate note still present: " + constants);
    }

    /** String literals may be in LDC or in a StringConcatFactory recipe bootstrap argument. */
    private static boolean hasFragment(Set<String> constants, String fragment) {
        return constants.stream().anyMatch(text -> text.contains(fragment));
    }

    private static Set<String> stringConstants(String className) throws IOException {
        String resource = className + ".class";
        try (InputStream input = HyperConduitClientEventsBytecodeTest.class.getClassLoader()
                .getResourceAsStream(resource)) {
            assertNotNull(input, "missing class resource: " + resource);
            Set<String> constants = new HashSet<>();
            new ClassReader(input).accept(new ClassVisitor(Opcodes.ASM9) {
                @Override
                public MethodVisitor visitMethod(int access, String name, String descriptor,
                                                 String signature, String[] exceptions) {
                    return new MethodVisitor(Opcodes.ASM9) {
                        @Override
                        public void visitLdcInsn(Object value) {
                            if (value instanceof String text) {
                                constants.add(text);
                            }
                        }

                        @Override
                        public void visitInvokeDynamicInsn(String name, String descriptor,
                                                           Handle bootstrapMethodHandle,
                                                           Object... bootstrapMethodArguments) {
                            if (!"java/lang/invoke/StringConcatFactory".equals(bootstrapMethodHandle.getOwner())
                                    || !"makeConcatWithConstants".equals(name)) {
                                return;
                            }
                            // Recipe first, then any \u0002 literal constants used by the recipe.
                            for (Object argument : bootstrapMethodArguments) {
                                if (argument instanceof String text) {
                                    constants.add(text);
                                }
                            }
                        }
                    };
                }
            }, ClassReader.SKIP_DEBUG | ClassReader.SKIP_FRAMES);
            return constants;
        }
    }
}
