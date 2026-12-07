#ifndef SERIAL_TOOL_APP_H
#define SERIAL_TOOL_APP_H

void RunApp(void);
void UIAppend(const char *text);
void UIAppendLog(const char *text);
void UIMonitorAppendJSON(const char *json);
void UIConnectionClosed(unsigned long long epoch);
int GoIsCurrentDisconnectedEpoch(unsigned long long epoch);
// Update download progress; total may be 0 when unknown.
void UIUpdateProgress(long long done, long long total);
// Packet display fields: timestamp, direction, HEX, ASCII, type, byte length.
void UIAddPacket(const char *ts, const char *dir, const char *hex, const char *ascii, const char *kind, int len);
void UIAddPacketJSON(const char *json);
char *GoConnections(void);
char *GoDisconnectTarget(char *id);
char *GoSendTarget(char *id, char *address, char *input, int asHex, char *eol);
void GoConnectionPolicy(int maximum, int latest);
char *GoValidateSend(char *input, int asHex, char *eol);
void UILoopDone(void);
char *GoToggleLoop(char *input, int asHex, char *eol, int count, int intervalMs);

char *GoListPorts(void);
char *GoConnect(char *name, int baud, int dataBits, int stopBits, char *parity, int hexView);
char *GoListen(char *address, int hexView);
char *GoConnectTCP(char *address, int hexView);
char *GoListenUDP(char *address, int hexView);
char *GoConnectUDP(char *address, int hexView);
char *GoStartSerialServer(char *serialName, int baud, int dataBits, int stopBits, char *parity,
                          char *protocol, char *role, char *address, int hexView);
char *GoConnectHTTP(char *url);
char *GoHTTPRequest(char *path);
char *GoHTTPSend(char *specJSON);
char *GoParseCURL(char *command);
char *GoFormatCURL(char *specJSON);
char *GoAddVSerial(char *address);
void GoRemoveVSerial(int id);
char *GoListVSerialLinks(void);
void GoDisconnect(void);
char *GoSend(char *text, int hexMode, char *eol);
char *GoNetworkSend(char *text, int hexMode, char *eol);
char *GoUDPSend(char *text, int hexMode, char *eol);
void GoSetHexView(int enabled);
char *GoDatabaseInfo(void);
char *GoExportDiagnosticBundle(char *destination);
char *GoRecoverFailedBatchSidecar(char *path);
// Caller frees returned strings. Run database analysis on a background UI queue.
char *GoListAnalysisDatabases(void);
char *GoAnalyzeDatabases(char *filenamesJSON, char *start, char *end, char *direction, int limit);
char *GoVersion(void);
int GoAutoUpdateEnabled(void);
void GoSetAutoUpdate(int on);
char *GoReleasesPage(void);
char *GoCheckUpdate(void);
char *GoDownloadUpdate(void);
void GoCancelUpdateDownload(void);
char *GoGetAISetting(char *key);
char *GoSetAISetting(char *key, char *value);
char *GoAIPreparePrompt(char *kind, char *transport, char *content);
char *GoAIStartStream(char *messagesJSON);
char *GoAIPollStream(unsigned long long id);
int GoAIStopStream(unsigned long long id);
char *GoSaveAnalysisMarkdown(char *filename, char *content);
char *GoStats(void);
char *GoFavoriteNames(void);
char *GoSaveFavorite(char *name, char *value);
void GoDeleteFavorite(char *name);
char *GoFavorite(char *name);
char *GoRecentSends(void);
char *GoChecksum(char *kind, char *input);
char *GoAnalyzePacket(char *transport, char *hex);
char *GoRecentSessions(void);
char *GoLocalIP(void);
char *GoLocalIPs(void);

#endif
