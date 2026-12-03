import ballerina/http;
import ballerina/io;
import ballerina/log;
import ballerina/task;

const string WORDS_FILE = "data/words.txt";

isolated task:JobId? currentJob = ();

class WordFetchJob {
    *task:Job;

    public function execute() {
        do {
            http:Client jokeClient = check new ("https://icanhazdadjoke.com");
            json response = check jokeClient->get("/", {"Accept": "application/json"});
            string joke = check response.joke;
            check io:fileWriteString(WORDS_FILE, joke + "\n", option = io:APPEND);
            log:printInfo("Fetched joke", joke = joke);
        } on fail error e {
            log:printError("Error fetching word", 'error = e);
        }
    }
}

service / on new http:Listener(8978) {

    resource function post 'start() returns string|error {
        lock {
            if currentJob != () {
                return "Task is already running";
            }
            task:JobId jobId = check task:scheduleJobRecurByFrequency(new WordFetchJob(), 2);
            currentJob = jobId;
        }
        return "Word collection started";
    }

    resource function post 'stop() returns string|error {
        lock {
            task:JobId? jobId = currentJob;
            if jobId is () {
                return "No task is currently running";
            }
            check task:unscheduleJob(jobId);
            currentJob = ();
        }
        return "Word collection stopped";
    }
}
