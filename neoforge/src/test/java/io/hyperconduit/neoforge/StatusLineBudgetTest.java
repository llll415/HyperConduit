package io.hyperconduit.neoforge;

import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** The F3 overlay must not grow past the available height; excess player blocks are omitted. */
class StatusLineBudgetTest {

    @Test
    void unlimitedKeepsEveryBlock() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(4, 4), Integer.MAX_VALUE);

        assertEquals(3 + 4 * 4, lines.size());
    }

    @Test
    void exactHeightKeepsEveryBlockWithoutHint() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(4, 4), 3 + 4 * 4);

        assertEquals(3 + 4 * 4, lines.size());
        assertTrue(lines.stream().noneMatch(line -> line.contains("已省略")));
    }

    @Test
    void shortHeightOmitsWholeBlocksAndAddsHint() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(4, 4), 9);

        assertEquals(8, lines.size());
        assertEquals("header-0", lines.get(0));
        assertTrue(lines.get(lines.size() - 1).contains("已省略 3 名玩家"));
        assertEquals(4, lines.stream().filter(line -> line.startsWith("block-")).count());
    }

    @Test
    void aBlockThatDoesNotFitIsNotPartiallyAdded() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(2, 4), 7);

        assertEquals(4, lines.size());
        assertTrue(lines.get(lines.size() - 1).contains("已省略 2 名玩家"));
        assertTrue(lines.stream().noneMatch(line -> line.startsWith("block-")));
    }

    @Test
    void fiveLineTunnelBlocksIncludeTheCodecLineInTheBudget() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(2, 5), 3 + 5 + 1);

        assertEquals(3 + 5 + 1, lines.size());
        assertEquals(5, lines.stream().filter(line -> line.startsWith("block-")).count());
        assertTrue(lines.get(lines.size() - 1).contains("已省略 1 名玩家"));
    }

    @Test
    void zeroHeightProducesNoOverlayLines() {
        List<String> lines = header();
        HyperConduitServerEvents.appendBlocks(lines, blocks(2, 4), 0);

        assertTrue(lines.isEmpty());
    }

    private static List<String> header() {
        List<String> lines = new ArrayList<>();
        lines.add("header-0");
        lines.add("header-1");
        lines.add("header-2");
        return lines;
    }

    private static List<List<String>> blocks(int count, int size) {
        List<List<String>> blocks = new ArrayList<>();
        for (int index = 0; index < count; index++) {
            List<String> block = new ArrayList<>();
            for (int line = 0; line < size; line++) {
                block.add("block-" + index + "-" + line);
            }
            blocks.add(block);
        }
        return blocks;
    }
}
