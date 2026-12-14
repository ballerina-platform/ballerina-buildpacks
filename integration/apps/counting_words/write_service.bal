import ballerina/file;
import ballerina/io;
import ballerina/log;

const string WATCH_DIR = "data";
const string WORD_COUNTS_FILE = "data/wordcounts.txt";

isolated int lastLineCount = 0;

listener file:Listener fileListener = check new ({
    path: WATCH_DIR,
    recursive: false
});

service on fileListener {
    remote function onCreate(file:FileEvent event) {
        do {
	        check processNewWords(event.name);
        } on fail var e {
        	log:printError("Error processing new words", e);
        }
    }

    remote function onModify(file:FileEvent event) {
        do {
	        check processNewWords(event.name);
        } on fail var e {
        	log:printError("Error processing modified words", e);
        }
    }

    remote function onDelete(file:FileEvent event) {
        if event.name.endsWith("words.txt") {
            lock {
                lastLineCount = 0;
            }
            log:printWarn("words.txt deleted — letter count reset");
        }
    }
}

function processNewWords(string filePath) returns error? {
    if !filePath.endsWith("words.txt") {
        return;
    }

    string[] allLines = check io:fileReadLines(filePath);

    int processFrom;
    lock {
        processFrom = lastLineCount;
        lastLineCount = allLines.length();
    }

    foreach string line in allLines.slice(processFrom) {
        string word = line.trim();
        if word == "" {
            continue;
        }
        string entry = string `${word} - ${word.length()}` + "\n";
        check io:fileWriteString(WORD_COUNTS_FILE, entry, option = io:APPEND);
        log:printInfo("Counted letters", word = word, letterCount = word.length());
    }
}
