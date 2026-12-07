#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#include <stdlib.h>
#include <string.h>
#include "app.h"
int RunLayoutChecks(id delegate, NSString *directory);

@interface AppDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, NSTableViewDataSource, NSTableViewDelegate, NSToolbarDelegate, NSTextFieldDelegate> {
    NSWindow *_window;
    NSWindow *_monitorWindow;
    NSWindow *_vsWindow;
    NSWindow *_toolboxWindow;
    NSWindow *_aiSettingsWindow;
    NSTableView *_vsTable;
    NSTableView *_dataTable;
    NSMutableArray *_packets;
    NSMutableArray *_visiblePackets;
    NSPopUpButton *_dirFilter;
    NSPopUpButton *_typeFilter, *_lengthFilter;
    NSComboBox *_vsIP;
    NSTextField *_vsPort;
    NSMutableArray *_vsList;
    NSPopUpButton *_mode, *_bridgeProtocol, *_role, *_history, *_sendHistory, *_favorites;
    NSComboBox *_ports, *_baud, *_data, *_stop, *_parity, *_eol, *_ip;
    NSTextField *_port, *_endpointLabel, *_roleLabel, *_ipLabel, *_portLabel, *_protocolLabel, *_status, *_interval, *_toolboxInput, *_toolboxOutput, *_searchField;
    NSArray *_serialControls;
    NSButton *_refresh, *_connect, *_hexView, *_hexSend, *_timerButton, *_quickTimerButton, *_loopButton, *_loopSend;
    NSTextField *_loopCount;
    NSTextView *_send, *_monitorLog, *_sysLog, *_analysisResult;
    NSTimer *_sendTimer;
    NSPopUpButton *_timeFilter;
    NSTextField *_statsLabel, *_selectionLabel;
    NSTextField *_analysisStats, *_analysisAIStatus;
    NSPopUpButton *_analysisScope;
    NSTextView *_detailView;
    NSView *_sendBackground, *_analysisSidebar;
    NSBox *_horizontalSeparator;
    NSTabView *_dataView, *_sendView;
    NSView *_leftPane, *_centerPane, *_rightPane;
    NSScrollView *_connectionScroll;
    NSStackView *_connectionCards;
    NSLayoutConstraint *_connectionWidth;
    NSTextField *_connectionDetail, *_connectionMetrics, *_peerInfo;
    NSWindow *_connectionsWindow;
    NSTableView *_connectionsTable;
    NSMutableArray *_connectionsList;
    NSTextField *_connTargetInput, *_connValidateLabel, *_maxConnField;
    NSPopUpButton *_connEol;
    NSButton *_connHexCheck, *_replyLatestCheck;
    BOOL _analysisVisible;
    NSStackView *_filterRow;
    NSView *_endpointForm, *_serialForm, *_networkForm, *_addressForm, *_protocolField, *_portField;
    BOOL _databaseBusy;
    NSInteger _rxCount, _txCount;
    BOOL _connected;
    BOOL _connecting;                    // 后台连接进行中,防止重复点击
    BOOL _closedWhileConnecting;         // 连接回调到达前已收到被动断开
    unsigned long long _closedWhileConnectingEpoch;
    BOOL _sending;                       // 后台手动发送进行中
    BOOL _timerSending;                  // 定时发送的上一拍仍在后台发送
    NSUInteger _timerGen;                // 定时器代数:每次开始/停止加一,识别晚到的结果
    BOOL _monitorPaused;
    BOOL _displayPaused;              // 暂停显示：只冻结表格，接收与入库继续
    NSButton *_displayPauseButton;
    NSInteger _displayBufferedCount;  // 暂停期间新到报文数量
    BOOL _aiEnabled;
    NSTextField *_aiBaseURL, *_aiModel, *_aiKey;
    NSButton *_aiEnabledButton;
    NSTextField *_aiKeyHint;
    NSString *_lastDatabaseReport;
    NSMutableArray *_aiMessages;         // 多轮对话消息（不含 system）
    NSMutableString *_aiDisplayMarkdown; // 展示与存档用的对话转写
    NSString *_aiMarkdownName;           // 本次会话存档文件名
    NSTextView *_aiTranscript;
    NSTextField *_aiQuestion, *_aiChatStatus;
    NSButton *_aiSendButton, *_aiClearButton;
    NSTimer *_aiPollTimer;
    NSString *_aiPendingPrompt;
    unsigned long long _aiStreamID;
    NSUInteger _aiAnswerStart;
    BOOL _aiBusy;
    NSMenuItem *_autoUpdateItem;         // “启动时自动检查更新”菜单项(带勾)
    BOOL _checkingUpdate;                // 防止重复触发检查
    NSWindow *_updateSheet;              // 下载进度 sheet
    NSProgressIndicator *_updateBar;
    NSTextField *_updateStatus;
    long long _updateTotal;              // 当前下载总字节,0 表示未知
    NSMutableArray *_monitorEntries;     // 监控条目 {ts,dir,conn,source,hex,ascii},限长
    NSMutableArray *_monitorPending;     // 待批量刷新的新条目
    BOOL _monitorFlushScheduled;         // 已排定一次批量刷新
    NSTextField *_monitorFilter;         // 关键字过滤
    NSButton *_monitorHexToggle;         // HEX / ASCII 切换
    // HTTP 工作区
    NSWindow *_httpWindow;
    NSPopUpButton *_httpMethod;
    NSComboBox *_httpURL;
    NSTextField *_httpTimeout, *_httpConnect;
    NSButton *_httpFollow, *_httpInsecure, *_httpPretty;
    NSTextView *_httpHeaders, *_httpBody, *_httpCurl, *_httpRespBody, *_httpRespHeaders;
    NSTextField *_httpStatus;
    NSString *_httpRawBody, *_httpPrettyBody; // 用于“格式化 JSON”开关切换
    BOOL _httpSending;
}
- (void)appendText:(NSString *)text;
- (void)appendMonitorEntry:(NSDictionary *)entry;
- (void)sendInBackground:(void (^)(NSString *message))done;
- (void)stopTimer;
- (void)addPacketWithTS:(NSString *)ts dir:(NSString *)dir hex:(NSString *)hex ascii:(NSString *)ascii kind:(NSString *)kind len:(NSInteger)len;
- (void)addPacketModel:(NSDictionary *)model;
- (void)reloadConnections;
- (void)updatePacketStats;
- (void)loopDone;
@end

// Draw with semantic AppKit colors so cards also follow dark appearance.
@interface WorkspaceView : NSView
@end
@implementation WorkspaceView
- (void)drawRect:(NSRect)rect { [NSColor.windowBackgroundColor setFill]; NSRectFill(self.bounds); }
@end

@interface ConnectionCard : NSView
@end
@implementation ConnectionCard
- (void)drawRect:(NSRect)rect {
    NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(self.bounds, 0.5, 0.5) xRadius:10 yRadius:10];
    [[NSColor.controlBackgroundColor blendedColorWithFraction:0.025 ofColor:NSColor.systemBlueColor] setFill]; [path fill];
    [[NSColor.separatorColor colorWithAlphaComponent:0.3] setStroke]; [path stroke];
}
@end

// A native table keeps file selection compact even with many rotated captures.
@interface DatabaseFilePicker : NSScrollView <NSTableViewDataSource> {
    NSArray *_filenames;
    NSTableView *_table;
}
- (id)initWithFilenames:(NSArray *)filenames;
- (NSArray *)selectedFilenames;
@end

@implementation DatabaseFilePicker
- (NSInteger)tag { return 101; }
- (id)initWithFilenames:(NSArray *)filenames {
    self = [super initWithFrame:NSMakeRect(0, 0, 420, 104)];
    if (self) {
        _filenames = [filenames copy];
        self.borderType = NSBezelBorder;
        self.hasVerticalScroller = YES;
        _table = [[NSTableView alloc] initWithFrame:self.contentView.bounds];
        _table.allowsMultipleSelection = YES;
        _table.allowsEmptySelection = YES;
        _table.usesAlternatingRowBackgroundColors = YES;
        _table.rowHeight = 22;
        _table.headerView = nil;
        _table.columnAutoresizingStyle = NSTableViewLastColumnOnlyAutoresizingStyle;
        NSTableColumn *column = [[[NSTableColumn alloc] initWithIdentifier:@"filename"] autorelease];
        column.width = 400;
        [_table addTableColumn:column];
        _table.dataSource = self;
        [_table setAccessibilityLabel:@"数据库文件，支持多选"];
        self.documentView = _table;
        if (filenames.count) [_table selectRowIndexes:[NSIndexSet indexSetWithIndex:filenames.count - 1] byExtendingSelection:NO];
    }
    return self;
}
- (NSInteger)numberOfRowsInTableView:(NSTableView *)table { return _filenames.count; }
- (id)tableView:(NSTableView *)table objectValueForTableColumn:(NSTableColumn *)column row:(NSInteger)row { return _filenames[row]; }
- (NSArray *)selectedFilenames {
    return [_filenames objectsAtIndexes:_table.selectedRowIndexes];
}
- (void)dealloc { _table.dataSource = nil; [_table release]; [_filenames release]; [super dealloc]; }
@end

static NSTextField *Label(NSString *text, NSRect frame) {
    NSTextField *label = [[[NSTextField alloc] initWithFrame:frame] autorelease];
    label.stringValue = text;
    label.editable = NO;
    label.selectable = NO;
    label.bordered = NO;
    label.drawsBackground = NO;
    label.usesSingleLineMode = YES;
    label.maximumNumberOfLines = 1;
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    return label;
}

// mdDisplayWidth 粗略估算字符串显示宽度：非 ASCII（中文等）按 2 计，用于对齐表格列。
static NSUInteger mdDisplayWidth(NSString *s) {
    NSUInteger w = 0;
    for (NSUInteger i = 0; i < s.length; i++) w += ([s characterAtIndex:i] >= 0x1100) ? 2 : 1;
    return w;
}

// mdAppendInline 把一行文本按 **加粗** 拆分后追加到富文本，其余按 base 字体。
static void mdAppendInline(NSMutableAttributedString *out, NSString *text, NSFont *base, NSColor *color) {
    NSFont *bold = [[NSFontManager sharedFontManager] convertFont:base toHaveTrait:NSBoldFontMask];
    NSDictionary *baseAttr = @{NSFontAttributeName: base, NSForegroundColorAttributeName: color};
    NSDictionary *boldAttr = @{NSFontAttributeName: bold, NSForegroundColorAttributeName: color};
    NSScanner *sc = [NSScanner scannerWithString:text];
    sc.charactersToBeSkipped = nil;
    while (!sc.isAtEnd) {
        NSString *chunk = nil;
        if ([sc scanUpToString:@"**" intoString:&chunk] && chunk.length) {
            [out appendAttributedString:[[[NSAttributedString alloc] initWithString:chunk attributes:baseAttr] autorelease]];
        }
        if ([sc scanString:@"**" intoString:NULL]) {
            NSString *b = nil;
            if ([sc scanUpToString:@"**" intoString:&b] && b.length) {
                [out appendAttributedString:[[[NSAttributedString alloc] initWithString:b attributes:boldAttr] autorelease]];
            }
            [sc scanString:@"**" intoString:NULL];
        }
    }
}

// mdPretty 把 Markdown 风格的分析结果渲染成可读富文本：标题、加粗、对齐表格、分隔线、项目符号。
static NSAttributedString *mdPretty(NSString *md) {
    NSColor *fg = NSColor.textColor, *sub = NSColor.secondaryLabelColor;
    NSFont *body = [NSFont systemFontOfSize:12.5];
    NSFont *h1 = [NSFont boldSystemFontOfSize:17], *h2 = [NSFont boldSystemFontOfSize:14.5], *h3 = [NSFont boldSystemFontOfSize:12.5];
    NSFont *mono = [NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular];
    NSMutableAttributedString *out = [[[NSMutableAttributedString alloc] init] autorelease];
    NSArray<NSString *> *lines = [md componentsSeparatedByString:@"\n"];
    NSCharacterSet *ws = [NSCharacterSet whitespaceCharacterSet];
    NSUInteger i = 0;
    while (i < lines.count) {
        NSString *trim = [lines[i] stringByTrimmingCharactersInSet:ws];
        if ([trim hasPrefix:@"|"]) {                                   // 表格块
            NSMutableArray<NSArray<NSString *> *> *rows = [NSMutableArray array];
            while (i < lines.count) {
                NSString *t = [lines[i] stringByTrimmingCharactersInSet:ws];
                if (![t hasPrefix:@"|"]) break;
                NSMutableArray *cells = [NSMutableArray array];
                for (NSString *c in [t componentsSeparatedByString:@"|"]) [cells addObject:[c stringByTrimmingCharactersInSet:ws]];
                if (cells.count && ![cells.firstObject length]) [cells removeObjectAtIndex:0];
                if (cells.count && ![cells.lastObject length]) [cells removeLastObject];
                [rows addObject:cells];
                i++;
            }
            NSUInteger cols = 0;
            for (NSArray *r in rows) cols = MAX(cols, r.count);
            if (!cols) continue;
            NSUInteger *w = calloc(cols, sizeof(NSUInteger));
            for (NSArray *r in rows) for (NSUInteger c = 0; c < r.count; c++) { NSUInteger l = mdDisplayWidth(r[c]); if (l > w[c]) w[c] = l; }
            for (NSArray *r in rows) {
                BOOL sep = r.count > 0;                                // 跳过 |---|:--- 分隔行
                for (NSString *c in r) { for (NSUInteger k = 0; k < c.length; k++) { unichar ch = [c characterAtIndex:k]; if (ch != '-' && ch != ':' && ch != ' ') { sep = NO; break; } } if (!sep) break; }
                if (sep) continue;
                NSMutableString *rs = [NSMutableString string];
                for (NSUInteger c = 0; c < cols; c++) {
                    NSString *cell = c < r.count ? r[c] : @"";
                    [rs appendString:cell];
                    for (NSInteger p = 0; p < (NSInteger)w[c] - (NSInteger)mdDisplayWidth(cell) + 2; p++) [rs appendString:@" "];
                }
                [rs appendString:@"\n"];
                [out appendAttributedString:[[[NSAttributedString alloc] initWithString:rs attributes:@{NSFontAttributeName: mono, NSForegroundColorAttributeName: fg}] autorelease]];
            }
            free(w);
            continue;
        }
        NSFont *hf = nil; NSString *content = trim;
        if ([trim hasPrefix:@"### "]) { hf = h3; content = [trim substringFromIndex:4]; }
        else if ([trim hasPrefix:@"## "]) { hf = h2; content = [trim substringFromIndex:3]; }
        else if ([trim hasPrefix:@"# "]) { hf = h1; content = [trim substringFromIndex:2]; }
        if (hf) {
            mdAppendInline(out, content, hf, fg);
            [out appendAttributedString:[[[NSAttributedString alloc] initWithString:@"\n" attributes:@{NSFontAttributeName: hf}] autorelease]];
            i++; continue;
        }
        if ([trim isEqualToString:@"---"] || [trim isEqualToString:@"***"] || [trim isEqualToString:@"___"]) {
            [out appendAttributedString:[[[NSAttributedString alloc] initWithString:@"──────────────────────\n" attributes:@{NSFontAttributeName: mono, NSForegroundColorAttributeName: sub}] autorelease]];
            i++; continue;
        }
        NSString *para = lines[i];
        if ([trim hasPrefix:@"- "] || [trim hasPrefix:@"* "]) para = [@"  • " stringByAppendingString:[trim substringFromIndex:2]];
        mdAppendInline(out, para, body, fg);
        [out appendAttributedString:[[[NSAttributedString alloc] initWithString:@"\n" attributes:@{NSFontAttributeName: body}] autorelease]];
        i++;
    }
    return out;
}

static NSComboBox *Combo(NSRect frame, NSArray *items, NSString *value) {
    NSComboBox *box = [[[NSComboBox alloc] initWithFrame:frame] autorelease];
    [box addItemsWithObjectValues:items];
    box.stringValue = value;
    box.numberOfVisibleItems = 10;
    return box;
}

static NSStackView *Row(NSArray<NSView *> *views) {
    NSStackView *row = [NSStackView stackViewWithViews:views];
    row.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    row.alignment = NSLayoutAttributeCenterY;
    row.spacing = 8;
    row.detachesHiddenViews = YES;
    for (NSView *view in views) {
        view.translatesAutoresizingMaskIntoConstraints = NO;
        [view setContentCompressionResistancePriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];
    }
    return row;
}

static void PinRow(NSView *row, NSView *parent, CGFloat top) {
    row.translatesAutoresizingMaskIntoConstraints = NO;
    [parent addSubview:row];
    [NSLayoutConstraint activateConstraints:@[
        [row.leadingAnchor constraintEqualToAnchor:parent.leadingAnchor constant:8],
        [row.trailingAnchor constraintLessThanOrEqualToAnchor:parent.trailingAnchor constant:-8],
        [row.topAnchor constraintEqualToAnchor:parent.topAnchor constant:top],
        [row.heightAnchor constraintEqualToConstant:30]
    ]];
}

static NSStackView *Column(NSArray<NSView *> *views, CGFloat spacing) {
    NSStackView *column = [NSStackView stackViewWithViews:views];
    column.orientation = NSUserInterfaceLayoutOrientationVertical;
    column.alignment = NSLayoutAttributeLeading;
    column.spacing = spacing;
    column.detachesHiddenViews = YES;
    for (NSView *view in views) {
        view.translatesAutoresizingMaskIntoConstraints = NO;
        [view.widthAnchor constraintEqualToAnchor:column.widthAnchor].active = YES;
    }
    return column;
}

static NSStackView *Field(NSTextField *label, NSView *input) {
    label.font = [NSFont systemFontOfSize:11 weight:NSFontWeightMedium];
    label.textColor = NSColor.secondaryLabelColor;
    return Column(@[label, input], 4);
}

static NSView *Card(NSString *title, NSArray<NSView *> *items) {
    NSTextField *heading = Label(title, NSZeroRect);
    heading.font = [NSFont systemFontOfSize:14 weight:NSFontWeightSemibold];
    heading.textColor = NSColor.systemBlueColor;
    NSStackView *content = Column([@[heading] arrayByAddingObjectsFromArray:items], 10);
    NSView *card = [[[ConnectionCard alloc] initWithFrame:NSZeroRect] autorelease];
    content.translatesAutoresizingMaskIntoConstraints = NO;
    [card addSubview:content];
    [NSLayoutConstraint activateConstraints:@[
        [content.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:14],
        [content.trailingAnchor constraintEqualToAnchor:card.trailingAnchor constant:-14],
        [content.topAnchor constraintEqualToAnchor:card.topAnchor constant:14],
        [content.bottomAnchor constraintEqualToAnchor:card.bottomAnchor constant:-14]
    ]];
    return card;
}

static NSTextField *StatusLines(NSInteger lines) {
    NSTextField *label = Label(@"", NSZeroRect);
    label.font = [NSFont systemFontOfSize:12];
    label.usesSingleLineMode = NO;
    label.maximumNumberOfLines = lines;
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    [label.heightAnchor constraintEqualToConstant:lines * 18].active = YES;
    return label;
}

static NSStackView *FormPair(NSView *first, NSView *second) {
    NSStackView *row = Row(@[first, second]);
    row.alignment = NSLayoutAttributeTop;
    row.distribution = NSStackViewDistributionFillEqually;
    row.spacing = 12;
    return row;
}

static void Item(NSMenu *menu, NSString *title, SEL action, NSString *key, NSEventModifierFlags mask) {
    NSMenuItem *item = [menu addItemWithTitle:title action:action keyEquivalent:key];
    item.keyEquivalentModifierMask = mask;
}

static void Submenu(NSMenu *mainMenu, NSString *title, NSMenu *submenu) {
    NSMenuItem *item = [mainMenu addItemWithTitle:title action:NULL keyEquivalent:@""];
    item.submenu = submenu;
}

// 监控窗口最多保留的条目数,超出丢最旧的,防止长时间跑吃内存。
static const NSUInteger kMonitorMaxEntries = 5000;
// 监控文本框的字符上限:增量追加与整表重绘共用,大包时条数上限不足以约束文本长度。
static const NSUInteger kMonitorMaxChars = 400000;

static NSString *humanBytes(long long n) {
    if (n < 1024) return [NSString stringWithFormat:@"%lld B", n];
    double v = (double)n;
    const char *units[] = {"KB", "MB", "GB"};
    int i = 0;
    v /= 1024;
    while (v >= 1024 && i < 2) { v /= 1024; i++; }
    return [NSString stringWithFormat:@"%.1f %s", v, units[i]];
}

@implementation AppDelegate
- (void)applicationDidFinishLaunching:(NSNotification *)note {
    [self buildMenu];
    _window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 1280, 700)
        styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
        backing:NSBackingStoreBuffered defer:NO];
    char *ver = GoVersion();
    NSString *version = [NSString stringWithUTF8String:ver ?: ""];
    free(ver);
    _window.title = [NSString stringWithFormat:@"CommBox v%@", version];
    _window.contentMinSize = NSMakeSize(1040, 700);
    _window.titleVisibility = NSWindowTitleVisible;
    _window.titlebarAppearsTransparent = NO;
    _window.toolbarStyle = NSWindowToolbarStyleUnifiedCompact;
    NSToolbar *toolbar = [[[NSToolbar alloc] initWithIdentifier:@"CommBoxToolbar"] autorelease];
    toolbar.delegate = self;
    toolbar.displayMode = NSToolbarDisplayModeIconAndLabel;
    toolbar.allowsUserCustomization = NO;
    _window.toolbar = toolbar;
    _window.delegate = self;
    [_window center];
    // Build against one stable content coordinate system; attaching the toolbar
    // must not resize only part of the controls during construction.
    NSView *view = [[[WorkspaceView alloc] initWithFrame:NSMakeRect(0, 0, 1280, 700)] autorelease];
    view.wantsLayer = YES;

    // 发送区底色（比窗口背景略深，区分数据区）
    NSView *sendBg = [[[ConnectionCard alloc] initWithFrame:NSMakeRect(310, 0, 710, 272)] autorelease];
    _sendBackground = sendBg;
    sendBg.autoresizingMask = NSViewMinXMargin;
    [view addSubview:sendBg];
    // 竖分隔线：左面板 | 右内容
    NSBox *vSep = [[[NSBox alloc] initWithFrame:NSMakeRect(309, 0, 2, 700)] autorelease];
    vSep.boxType = NSBoxSeparator; vSep.autoresizingMask = NSViewHeightSizable;
    [view addSubview:vSep];
    // 横分隔线：数据区 | 发送区
    NSBox *hSep = [[[NSBox alloc] initWithFrame:NSMakeRect(310, 272, 710, 1)] autorelease];
    _horizontalSeparator = hSep;
    hSep.boxType = NSBoxSeparator; hSep.autoresizingMask = NSViewMinXMargin;
    [view addSubview:hSep];

    NSBox *config = [[[NSBox alloc] initWithFrame:NSMakeRect(20, 20, 280, 660)] autorelease];
    config.title = @"连接配置";
    config.autoresizingMask = NSViewHeightSizable;
    [view addSubview:config];

    NSTextField *modeLabel = Label(@"工作模式", NSMakeRect(40, 620, 100, 22));
    [view addSubview:modeLabel];
    _mode = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(40, 586, 240, 30) pullsDown:NO];
    [_mode addItemsWithTitles:@[@"串口", @"TCP", @"UDP", @"串口服务器", @"HTTP 客户端"]];
    _mode.target = self; _mode.action = @selector(modeChanged:);
    [view addSubview:_mode];

    _endpointLabel = [Label(@"串口", NSMakeRect(40, 548, 150, 22)) retain];
    [view addSubview:_endpointLabel];
    _ports = [Combo(NSMakeRect(40, 514, 174, 30), @[], @"") retain];
    [view addSubview:_ports];
    _refresh = [[NSButton buttonWithTitle:@"刷新" target:self action:@selector(refresh:)] retain];
    _refresh.frame = NSMakeRect(220, 514, 60, 30); [view addSubview:_refresh];

    NSTextField *baudLabel = Label(@"波特率", NSMakeRect(40, 466, 100, 22)); [view addSubview:baudLabel];
    NSTextField *dataLabel = Label(@"数据位", NSMakeRect(165, 466, 100, 22)); [view addSubview:dataLabel];
    _baud = [Combo(NSMakeRect(40, 432, 110, 30), @[@"1200",@"2400",@"4800",@"9600",@"19200",@"38400",@"57600",@"115200",@"230400",@"460800",@"921600"], @"115200") retain];
    _data = [Combo(NSMakeRect(165, 432, 115, 30), @[@"5",@"6",@"7",@"8"], @"8") retain];
    [view addSubview:_baud]; [view addSubview:_data];
    NSTextField *parityLabel = Label(@"校验位", NSMakeRect(40, 388, 100, 22)); [view addSubview:parityLabel];
    NSTextField *stopLabel = Label(@"停止位", NSMakeRect(165, 388, 100, 22)); [view addSubview:stopLabel];
    _parity = [Combo(NSMakeRect(40, 354, 110, 30), @[@"无校验",@"奇校验",@"偶校验"], @"无校验") retain];
    _stop = [Combo(NSMakeRect(165, 354, 115, 30), @[@"1",@"2"], @"1") retain];
    [view addSubview:_parity]; [view addSubview:_stop];
    _serialControls = [[NSArray alloc] initWithObjects:baudLabel, dataLabel, parityLabel, stopLabel, _baud, _data, _parity, _stop, nil];

    // 网络控件:协议(仅串口服务器)、角色(服务端/客户端)、IP、端口。位置由 modeChanged 按模式重排。
    _protocolLabel = [Label(@"网络协议", NSMakeRect(40, 310, 100, 22)) retain]; [view addSubview:_protocolLabel];
    _bridgeProtocol = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(40, 278, 110, 30) pullsDown:NO];
    [_bridgeProtocol addItemsWithTitles:@[@"TCP", @"UDP"]]; [view addSubview:_bridgeProtocol];
    _roleLabel = [Label(@"角色", NSMakeRect(165, 310, 100, 22)) retain]; [view addSubview:_roleLabel];
    _role = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(165, 278, 115, 30) pullsDown:NO];
    [_role addItemsWithTitles:@[@"服务端", @"客户端"]];
    _role.target = self; _role.action = @selector(roleChanged:); [view addSubview:_role];
    _ipLabel = [Label(@"IP 地址", NSMakeRect(40, 242, 100, 22)) retain]; [view addSubview:_ipLabel];
    _ip = [Combo(NSMakeRect(40, 208, 150, 30), @[], @"") retain]; // 可下拉选择本机 IP,也可手输
    [view addSubview:_ip];
    _portLabel = [Label(@"端口", NSMakeRect(196, 242, 84, 22)) retain]; [view addSubview:_portLabel];
    _port = [[NSTextField alloc] initWithFrame:NSMakeRect(196, 208, 84, 30)];
    _port.placeholderString = @"9000"; [view addSubview:_port];

    _status = [Label(@"● 未连接", NSMakeRect(30, 150, 260, 52)) retain];
    _status.alignment = NSTextAlignmentCenter;
    _status.textColor = NSColor.secondaryLabelColor;
    _status.usesSingleLineMode = NO;
    _status.maximumNumberOfLines = 3;
    ((NSTextFieldCell *)_status.cell).wraps = YES;
    [view addSubview:_status];
    _connect = [[NSButton buttonWithTitle:@"连接" target:self action:@selector(toggleConnect:)] retain];
    _connect.frame = NSMakeRect(40, 112, 240, 36); _connect.keyEquivalent = @"\r";
    [view addSubview:_connect];
    _history = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(40, 72, 240, 28) pullsDown:YES];
    [_history addItemWithTitle:@"历史连接"];
    _history.target = self; _history.action = @selector(historySelected:);
    [view addSubview:_history];
    NSTextField *addressHint = Label(@"服务端绑定本机地址，客户端填写远程地址", NSMakeRect(40, 34, 240, 22));
    addressHint.font = [NSFont systemFontOfSize:11]; addressHint.textColor = NSColor.tertiaryLabelColor;
    addressHint.alignment = NSTextAlignmentCenter; [view addSubview:addressHint];
    for (NSView *control in @[modeLabel, _mode, _endpointLabel, _ports, _refresh, baudLabel, dataLabel, _baud, _data,
                              parityLabel, stopLabel, _parity, _stop, _protocolLabel, _bridgeProtocol, _roleLabel, _role,
                              _ipLabel, _ip, _portLabel, _port, _status, _connect, _history, addressHint]) {
        control.autoresizingMask = NSViewMinYMargin | NSViewMaxXMargin;
    }

    NSTextField *receiveTitle = Label(@"接收数据", NSMakeRect(320, 655, 120, 24));
    receiveTitle.font = [NSFont boldSystemFontOfSize:14];
    receiveTitle.autoresizingMask = NSViewMinYMargin;
    [view addSubview:receiveTitle];
    _statsLabel = [Label(@"", NSMakeRect(444, 655, 140, 22)) retain];
    _statsLabel.font = [NSFont systemFontOfSize:11];
    _statsLabel.textColor = NSColor.secondaryLabelColor;
    _statsLabel.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_statsLabel];
    _hexView = [[NSButton checkboxWithTitle:@"ASCII 列" target:self action:@selector(hexViewChanged:)] retain];
    _hexView.frame = NSMakeRect(590, 653, 90, 26);
    _hexView.autoresizingMask = NSViewMinXMargin | NSViewMinYMargin;
    [view addSubview:_hexView];
    _hexView.state = NSControlStateValueOn;
    GoSetHexView(1);
    NSButton *monitor = [NSButton buttonWithTitle:@"监控窗口" target:self action:@selector(openMonitor:)];
    monitor.frame = NSMakeRect(700, 652, 110, 28);
    monitor.autoresizingMask = NSViewMinXMargin | NSViewMinYMargin;
    [view addSubview:monitor];
    NSButton *export = [NSButton buttonWithTitle:@"导出" target:self action:@selector(exportLog:)];
    export.frame = NSMakeRect(820, 652, 90, 28);
    export.autoresizingMask = NSViewMinXMargin | NSViewMinYMargin;
    [view addSubview:export];
    NSButton *clear = [NSButton buttonWithTitle:@"清空" target:self action:@selector(clear:)];
    clear.frame = NSMakeRect(930, 652, 90, 28);
    clear.autoresizingMask = NSViewMinXMargin | NSViewMinYMargin;
    [view addSubview:clear];

    NSTextField *searchLabel = Label(@"搜索", NSMakeRect(320, 616, 40, 22));
    searchLabel.autoresizingMask = NSViewMinYMargin;
    [view addSubview:searchLabel];
    _searchField = [[NSSearchField alloc] initWithFrame:NSMakeRect(360, 612, 190, 26)];
    _searchField.placeholderString = @"搜索 HEX / ASCII";
    _searchField.delegate = self;
    _searchField.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_searchField];
    _dirFilter = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(558, 610, 70, 28) pullsDown:NO];
    [_dirFilter addItemsWithTitles:@[@"全部方向", @"RX", @"TX"]];
    _dirFilter.target = self; _dirFilter.action = @selector(applyFilter);
    _dirFilter.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_dirFilter];
    _typeFilter = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(634, 610, 70, 28) pullsDown:NO];
    [_typeFilter addItemsWithTitles:@[@"全部类型", @"ASCII", @"HEX"]];
    _typeFilter.target = self; _typeFilter.action = @selector(applyFilter);
    _typeFilter.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_typeFilter];
    _lengthFilter = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(710, 610, 70, 28) pullsDown:NO];
    [_lengthFilter addItemsWithTitles:@[@"全部长度", @"1–8 B", @"9–64 B", @"65 B 以上"]];
    _lengthFilter.target = self; _lengthFilter.action = @selector(applyFilter);
    _lengthFilter.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_lengthFilter];
    NSButton *filterBtn = [NSButton buttonWithTitle:@"过滤" target:self action:@selector(applyFilter)];
    filterBtn.frame = NSMakeRect(892, 610, 56, 28);
    filterBtn.autoresizingMask = NSViewMinYMargin;
    [view addSubview:filterBtn];
    NSButton *clearFilterBtn = [NSButton buttonWithTitle:@"清除" target:self action:@selector(clearFilter)];
    clearFilterBtn.frame = NSMakeRect(954, 610, 60, 28);
    clearFilterBtn.autoresizingMask = NSViewMinYMargin;
    [view addSubview:clearFilterBtn];
    _timeFilter = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(786, 610, 100, 28) pullsDown:NO];
    [_timeFilter addItemsWithTitles:@[@"全部时间", @"近 1 分钟", @"近 5 分钟", @"近 30 分钟"]];
    _timeFilter.target = self; _timeFilter.action = @selector(applyFilter);
    _timeFilter.autoresizingMask = NSViewMinYMargin;
    [view addSubview:_timeFilter];
    [searchLabel removeFromSuperview];
    [filterBtn removeFromSuperview];
    clearFilterBtn.title = @"重置";
    _displayPauseButton = [[NSButton buttonWithTitle:@"暂停显示" target:self action:@selector(toggleDisplayPause:)] retain];
    _displayPauseButton.toolTip = @"仅冻结表格显示；接收与入库继续运行";
    _displayPauseButton.autoresizingMask = NSViewMinYMargin;
    _filterRow = Row(@[_searchField, _dirFilter, _typeFilter, _lengthFilter, _timeFilter, _displayPauseButton, clearFilterBtn]);
    [_displayPauseButton.widthAnchor constraintEqualToConstant:96].active = YES;
    [_searchField.widthAnchor constraintEqualToConstant:160].active = YES;
    for (NSPopUpButton *filter in @[_dirFilter, _typeFilter, _lengthFilter, _timeFilter]) {
        [filter.widthAnchor constraintEqualToConstant:96].active = YES;
    }
    _filterRow.frame = NSMakeRect(320, 610, 700, 30);
    [view addSubview:_filterRow];

    NSTabView *tabView = [[NSTabView alloc] initWithFrame:NSMakeRect(320, 276, 700, 334)];
    _dataView = tabView;
    tabView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;

    // 数据 Tab — NSTableView 结构化报文表格
    _packets = [[NSMutableArray alloc] init];
    _visiblePackets = [[NSMutableArray alloc] init];
    // 数据 tab 容器：表格(上，可伸缩) + 详情(下，固定 90px)
    NSView *dataContainer = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 700, 334)] autorelease];
    dataContainer.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;

    // 详情区（底部固定 90px）
    NSScrollView *detailScroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, 360, 90)] autorelease];
    detailScroll.borderType = NSBezelBorder; detailScroll.hasVerticalScroller = YES;
    detailScroll.autoresizingMask = NSViewWidthSizable;
    _detailView = [[NSTextView alloc] initWithFrame:detailScroll.contentView.bounds];
    _detailView.editable = NO;
    _detailView.font = [NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular];
    _detailView.autoresizingMask = NSViewWidthSizable;
    detailScroll.documentView = _detailView;
    [dataContainer addSubview:detailScroll];
    NSButton *selectAll = [NSButton buttonWithTitle:@"全选" target:self action:@selector(selectAllPackets:)];
    selectAll.frame = NSMakeRect(370, 50, 58, 28); selectAll.autoresizingMask = NSViewMinXMargin; [dataContainer addSubview:selectAll];
    NSButton *clearSelection = [NSButton buttonWithTitle:@"取消选择" target:self action:@selector(clearPacketSelection:)];
    clearSelection.frame = NSMakeRect(434, 50, 78, 28); clearSelection.autoresizingMask = NSViewMinXMargin; [dataContainer addSubview:clearSelection];
    NSButton *invertSelection = [NSButton buttonWithTitle:@"反选" target:self action:@selector(invertPacketSelection:)];
    invertSelection.frame = NSMakeRect(518, 50, 58, 28); invertSelection.autoresizingMask = NSViewMinXMargin; [dataContainer addSubview:invertSelection];
    NSButton *analyzeSelected = [NSButton buttonWithTitle:@"分析选中数据" target:self action:@selector(analyzeSelected:)];
    analyzeSelected.frame = NSMakeRect(544, 50, 72, 28); analyzeSelected.autoresizingMask = NSViewMinXMargin; [dataContainer addSubview:analyzeSelected];
    NSButton *aiAnalyze = [NSButton buttonWithTitle:@"分析中心" target:self action:@selector(openAnalysisCenter:)];
    aiAnalyze.frame = NSMakeRect(620, 50, 70, 28); aiAnalyze.autoresizingMask = NSViewMinXMargin; [dataContainer addSubview:aiAnalyze];
    _selectionLabel = [[NSTextField alloc] initWithFrame:NSMakeRect(370, 15, 320, 24)];
    _selectionLabel.editable = NO; _selectionLabel.bordered = NO; _selectionLabel.drawsBackground = NO;
    _selectionLabel.textColor = NSColor.secondaryLabelColor; _selectionLabel.autoresizingMask = NSViewMinXMargin;
    _selectionLabel.stringValue = @"已选择 0 条";
    [dataContainer addSubview:_selectionLabel];

    // Dedicated selection row leaves the full width below it for packet details.
    NSStackView *selectionRow = Row(@[selectAll, clearSelection, invertSelection, analyzeSelected, aiAnalyze]);
    PinRow(selectionRow, dataContainer, 0);
    _selectionLabel.translatesAutoresizingMaskIntoConstraints = NO;
    _selectionLabel.font = [NSFont systemFontOfSize:11];
    _selectionLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    _selectionLabel.maximumNumberOfLines = 1;
    detailScroll.translatesAutoresizingMaskIntoConstraints = NO;
    [NSLayoutConstraint activateConstraints:@[
        [_selectionLabel.leadingAnchor constraintEqualToAnchor:dataContainer.leadingAnchor constant:8],
        [_selectionLabel.trailingAnchor constraintEqualToAnchor:dataContainer.trailingAnchor constant:-8],
        [_selectionLabel.topAnchor constraintEqualToAnchor:selectionRow.bottomAnchor constant:4],
        [_selectionLabel.heightAnchor constraintEqualToConstant:20],
        [detailScroll.leadingAnchor constraintEqualToAnchor:dataContainer.leadingAnchor],
        [detailScroll.trailingAnchor constraintEqualToAnchor:dataContainer.trailingAnchor],
        [detailScroll.bottomAnchor constraintEqualToAnchor:dataContainer.bottomAnchor],
        [detailScroll.heightAnchor constraintEqualToConstant:56]
    ]];

    NSBox *detailSep = [[[NSBox alloc] initWithFrame:NSMakeRect(0, 56, 700, 1)] autorelease];
    detailSep.boxType = NSBoxSeparator; detailSep.autoresizingMask = NSViewWidthSizable;
    [dataContainer addSubview:detailSep];

    // 数据表格（91px 以上，随窗口伸缩）
    NSScrollView *dataScroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 91, 700, 243)] autorelease];
    dataScroll.borderType = NSBezelBorder; dataScroll.hasVerticalScroller = YES; dataScroll.hasHorizontalScroller = YES;
    dataScroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    dataScroll.translatesAutoresizingMaskIntoConstraints = NO;
    _dataTable = [[NSTableView alloc] initWithFrame:dataScroll.contentView.bounds];
    _dataTable.font = [NSFont monospacedSystemFontOfSize:12 weight:NSFontWeightRegular];
    _dataTable.usesAlternatingRowBackgroundColors = YES;
    _dataTable.allowsMultipleSelection = YES;
    _dataTable.dataSource = self; _dataTable.delegate = self;
    NSTableColumn *tc0 = [[[NSTableColumn alloc] initWithIdentifier:@"ts"] autorelease];
    tc0.title = @"时间"; tc0.width = 100; [_dataTable addTableColumn:tc0];
    NSTableColumn *tc1 = [[[NSTableColumn alloc] initWithIdentifier:@"dir"] autorelease];
    tc1.title = @"方向"; tc1.width = 45; [_dataTable addTableColumn:tc1];
    NSTableColumn *tc2 = [[[NSTableColumn alloc] initWithIdentifier:@"hex"] autorelease];
    tc2.title = @"HEX"; tc2.width = 300; [_dataTable addTableColumn:tc2];
    NSTableColumn *tc3 = [[[NSTableColumn alloc] initWithIdentifier:@"ascii"] autorelease];
    tc3.title = @"ASCII"; tc3.width = 180; [_dataTable addTableColumn:tc3];
    NSTableColumn *tcSrc = [[[NSTableColumn alloc] initWithIdentifier:@"endpoint"] autorelease];
    tcSrc.title = @"来源"; tcSrc.width = 140; [_dataTable addTableColumn:tcSrc];
    NSTableColumn *tc4 = [[[NSTableColumn alloc] initWithIdentifier:@"len"] autorelease];
    tc4.title = @"长度"; tc4.width = 65; [_dataTable addTableColumn:tc4];
    NSTableColumn *tc5 = [[[NSTableColumn alloc] initWithIdentifier:@"protocol"] autorelease];
    tc5.title = @"协议"; tc5.width = 90; [_dataTable addTableColumn:tc5];
    NSTableColumn *tc6 = [[[NSTableColumn alloc] initWithIdentifier:@"status"] autorelease];
    tc6.title = @"状态"; tc6.width = 65; [_dataTable addTableColumn:tc6];
    NSTableColumn *tc7 = [[[NSTableColumn alloc] initWithIdentifier:@"response"] autorelease];
    tc7.title = @"响应时间"; tc7.width = 80; [_dataTable addTableColumn:tc7];
    dataScroll.documentView = _dataTable;
    _dataTable.rowHeight = 22;
    NSMenu *tableMenu = [[[NSMenu alloc] initWithTitle:@""] autorelease];
    [tableMenu addItemWithTitle:@"复制 HEX" action:@selector(copyPacketHex:) keyEquivalent:@""];
    [tableMenu addItemWithTitle:@"复制 ASCII" action:@selector(copyPacketASCII:) keyEquivalent:@""];
    [tableMenu addItemWithTitle:@"复制整行" action:@selector(copyPacketAll:) keyEquivalent:@""];
    [tableMenu addItemWithTitle:@"本地分析" action:@selector(analyzePacket:) keyEquivalent:@""];
    _dataTable.menu = tableMenu;
    [dataContainer addSubview:dataScroll];
    [NSLayoutConstraint activateConstraints:@[
        [dataScroll.leadingAnchor constraintEqualToAnchor:dataContainer.leadingAnchor],
        [dataScroll.trailingAnchor constraintEqualToAnchor:dataContainer.trailingAnchor],
        [dataScroll.topAnchor constraintEqualToAnchor:_selectionLabel.bottomAnchor constant:4],
        [dataScroll.bottomAnchor constraintEqualToAnchor:detailScroll.topAnchor constant:-6]
    ]];

    NSTabViewItem *dataItem = [[[NSTabViewItem alloc] initWithIdentifier:@"data"] autorelease];
    dataItem.label = @"接收数据"; dataItem.view = dataContainer;
    [tabView addTabViewItem:dataItem];

    NSView *logContainer = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 700, 290)] autorelease];
    logContainer.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    NSButton *logClear = [NSButton buttonWithTitle:@"清空" target:self action:@selector(clearLog:)];
    logClear.frame = NSMakeRect(430, 258, 80, 28); logClear.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [logContainer addSubview:logClear];
    NSButton *logCopy = [NSButton buttonWithTitle:@"复制" target:self action:@selector(copyLog:)];
    logCopy.frame = NSMakeRect(520, 258, 80, 28); logCopy.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [logContainer addSubview:logCopy];
    NSButton *logExport = [NSButton buttonWithTitle:@"导出" target:self action:@selector(exportSysLog:)];
    logExport.frame = NSMakeRect(610, 258, 80, 28); logExport.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [logContainer addSubview:logExport];
    NSScrollView *logScroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, 700, 250)] autorelease];
    logScroll.borderType = NSBezelBorder; logScroll.hasVerticalScroller = YES;
    logScroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _sysLog = [[NSTextView alloc] initWithFrame:logScroll.contentView.bounds];
    _sysLog.editable = NO; _sysLog.font = [NSFont monospacedSystemFontOfSize:13 weight:NSFontWeightRegular];
    _sysLog.autoresizingMask = NSViewWidthSizable; logScroll.documentView = _sysLog;
    [logContainer addSubview:logScroll];
    NSTabViewItem *logItem = [[[NSTabViewItem alloc] initWithIdentifier:@"log"] autorelease];
    logItem.label = @"日志"; logItem.view = logContainer;
    [tabView addTabViewItem:logItem];

    [view addSubview:tabView];

    NSTabView *sendTabView = [[[NSTabView alloc] initWithFrame:NSMakeRect(320, 8, 700, 258)] autorelease];
    _sendView = sendTabView;
    sendTabView.autoresizingMask = NSViewWidthSizable;

    NSView *sendDataContainer = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 700, 212)] autorelease];
    sendDataContainer.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _hexSend = [[NSButton checkboxWithTitle:@"HEX 发送" target:nil action:nil] retain];
    _hexSend.state = NSControlStateValueOn;
    _hexSend.frame = NSMakeRect(0, 166, 100, 26); _hexSend.autoresizingMask = NSViewMinYMargin; [sendDataContainer addSubview:_hexSend];
    NSTextField *eolLabel = Label(@"行尾", NSMakeRect(110, 168, 36, 24));
    [sendDataContainer addSubview:eolLabel];
    _eol = [Combo(NSMakeRect(148, 164, 80, 30), @[@"无",@"LF",@"CR",@"CRLF"], @"无") retain];
    _eol.autoresizingMask = NSViewMinYMargin; [sendDataContainer addSubview:_eol];
    NSTextField *hint = Label(@"HEX 示例：01 03 00 00 00 02", NSMakeRect(246, 168, 280, 24));
    hint.textColor = NSColor.secondaryLabelColor; hint.autoresizingMask = NSViewMinYMargin; [sendDataContainer addSubview:hint];

    NSTextField *historyLabel = Label(@"历史", NSMakeRect(0, 132, 40, 24));
    [sendDataContainer addSubview:historyLabel];
    _sendHistory = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(40, 128, 140, 26) pullsDown:NO];
    _sendHistory.target = self; _sendHistory.action = @selector(sendHistorySelected:);
    [sendDataContainer addSubview:_sendHistory];
    NSTextField *favoriteLabel = Label(@"收藏", NSMakeRect(188, 132, 40, 24));
    [sendDataContainer addSubview:favoriteLabel];
    _favorites = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(228, 128, 140, 26) pullsDown:NO];
    _favorites.target = self; _favorites.action = @selector(favoriteSelected:);
    [sendDataContainer addSubview:_favorites];
    NSButton *favBtn = [NSButton buttonWithTitle:@"收藏当前" target:self action:@selector(saveFavorite:)];
    favBtn.frame = NSMakeRect(376, 126, 90, 28); [sendDataContainer addSubview:favBtn];
    NSButton *delBtn = [NSButton buttonWithTitle:@"删除" target:self action:@selector(deleteFavorite:)];
    delBtn.frame = NSMakeRect(470, 126, 70, 28); [sendDataContainer addSubview:delBtn];
    NSTextField *intervalLabel = Label(@"间隔(ms)", NSMakeRect(540, 132, 58, 24));
    [sendDataContainer addSubview:intervalLabel];
    _interval = [[NSTextField alloc] initWithFrame:NSMakeRect(598, 128, 102, 30)];
    _interval.stringValue = @"1000"; _interval.alignment = NSTextAlignmentRight;
    _interval.autoresizingMask = NSViewMinXMargin; [sendDataContainer addSubview:_interval];

    NSScrollView *sendScroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 8, 590, 114)] autorelease];
    sendScroll.borderType = NSBezelBorder; sendScroll.hasVerticalScroller = YES; sendScroll.autoresizingMask = NSViewWidthSizable;
    _send = [[NSTextView alloc] initWithFrame:sendScroll.contentView.bounds];
    _send.font = [NSFont monospacedSystemFontOfSize:13 weight:NSFontWeightRegular];
    _send.autoresizingMask = NSViewWidthSizable; sendScroll.documentView = _send; [sendDataContainer addSubview:sendScroll];
    NSButton *sendButton = [NSButton buttonWithTitle:@"发送一次" target:self action:@selector(send:)];
    sendButton.bezelColor = NSColor.systemBlueColor;
    sendButton.frame = NSMakeRect(605, 68, 95, 54); sendButton.autoresizingMask = NSViewMinXMargin; [sendDataContainer addSubview:sendButton];
    _quickTimerButton = [[NSButton buttonWithTitle:@"开始定时" target:self action:@selector(toggleTimer:)] retain];
    _quickTimerButton.frame = NSMakeRect(605, 8, 95, 54); _quickTimerButton.autoresizingMask = NSViewMinXMargin; [sendDataContainer addSubview:_quickTimerButton];

    PinRow(Row(@[_hexSend, eolLabel, _eol, intervalLabel, _interval, hint]), sendDataContainer, 4);
    PinRow(Row(@[historyLabel, _sendHistory, favoriteLabel, _favorites, favBtn, delBtn]), sendDataContainer, 40);
    [_eol.widthAnchor constraintEqualToConstant:75].active = YES;
    [_interval.widthAnchor constraintEqualToConstant:80].active = YES;
    [_sendHistory.widthAnchor constraintEqualToConstant:130].active = YES;
    [_favorites.widthAnchor constraintEqualToConstant:130].active = YES;
    // Long saved messages must not enlarge the popup or cover adjacent actions.
    [_sendHistory setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_favorites setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    NSStackView *sendActions = [NSStackView stackViewWithViews:@[sendButton, _quickTimerButton]];
    sendActions.orientation = NSUserInterfaceLayoutOrientationVertical;
    sendActions.alignment = NSLayoutAttributeWidth;
    sendActions.spacing = 8;
    sendActions.translatesAutoresizingMaskIntoConstraints = NO;
    sendScroll.translatesAutoresizingMaskIntoConstraints = NO;
    [sendDataContainer addSubview:sendActions];
    [NSLayoutConstraint activateConstraints:@[
        [sendActions.trailingAnchor constraintEqualToAnchor:sendDataContainer.trailingAnchor constant:-8],
        [sendActions.topAnchor constraintEqualToAnchor:sendDataContainer.topAnchor constant:80],
        [sendActions.widthAnchor constraintEqualToConstant:100],
        [sendScroll.leadingAnchor constraintEqualToAnchor:sendDataContainer.leadingAnchor constant:8],
        [sendScroll.trailingAnchor constraintEqualToAnchor:sendActions.leadingAnchor constant:-8],
        [sendScroll.topAnchor constraintEqualToAnchor:sendDataContainer.topAnchor constant:80],
        [sendScroll.bottomAnchor constraintEqualToAnchor:sendDataContainer.bottomAnchor constant:-8]
    ]];

    NSTabViewItem *sendDataItem = [[[NSTabViewItem alloc] initWithIdentifier:@"send"] autorelease];
    sendDataItem.label = @"发送数据"; sendDataItem.view = sendDataContainer;
    [sendTabView addTabViewItem:sendDataItem];

    NSView *timerContainer = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 700, 212)] autorelease];
    timerContainer.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _loopSend = [[NSButton checkboxWithTitle:@"循环" target:nil action:nil] retain];
    _loopSend.frame = NSMakeRect(0, 166, 52, 26); _loopSend.autoresizingMask = NSViewMinYMargin; [timerContainer addSubview:_loopSend];
    NSTextField *countLabel = Label(@"次数(0=一直)", NSMakeRect(58, 168, 92, 24));
    [timerContainer addSubview:countLabel];
    _loopCount = [[NSTextField alloc] initWithFrame:NSMakeRect(152, 164, 60, 28)];
    _loopCount.placeholderString = @"0=∞"; _loopCount.stringValue = @"0";
    _loopCount.autoresizingMask = NSViewMinYMargin; [timerContainer addSubview:_loopCount];
    NSTextField *timerHint = Label(@"间隔和发送内容已移至“发送数据”页", NSMakeRect(230, 168, 300, 24));
    timerHint.textColor = NSColor.secondaryLabelColor; [timerContainer addSubview:timerHint];
    _loopButton = [[NSButton buttonWithTitle:@"循环发送" target:self action:@selector(toggleLoop:)] retain];
    _loopButton.frame = NSMakeRect(0, 82, 150, 54); [timerContainer addSubview:_loopButton];
    _timerButton = [[NSButton buttonWithTitle:@"开始定时" target:self action:@selector(toggleTimer:)] retain];
    _timerButton.frame = NSMakeRect(160, 82, 150, 54); [timerContainer addSubview:_timerButton];
    PinRow(Row(@[_loopSend, countLabel, _loopCount, timerHint]), timerContainer, 4);
    [_loopCount.widthAnchor constraintEqualToConstant:65].active = YES;
    PinRow(Row(@[_loopButton, _timerButton]), timerContainer, 48);

    NSTabViewItem *timerItem = [[[NSTabViewItem alloc] initWithIdentifier:@"timer"] autorelease];
    timerItem.label = @"定时发送"; timerItem.view = timerContainer;
    [sendTabView addTabViewItem:timerItem];
    [view addSubview:sendTabView];

    NSBox *analysisSidebar = [[[NSBox alloc] initWithFrame:NSMakeRect(1045, 20, 215, 680)] autorelease];
    _analysisSidebar = analysisSidebar;
    analysisSidebar.title = @"分析中心";
    analysisSidebar.boxType = NSBoxPrimary;
    analysisSidebar.autoresizingMask = NSViewMinXMargin | NSViewHeightSizable;
    [view addSubview:analysisSidebar];
    NSView *analysisView = analysisSidebar.contentView;
    NSTextField *localTitle = Label(@"本地分析", NSMakeRect(16, 610, 180, 24));
    localTitle.font = [NSFont boldSystemFontOfSize:14]; [analysisView addSubview:localTitle];
    _analysisScope = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(16, 570, 180, 28) pullsDown:NO];
    [_analysisScope addItemsWithTitles:@[@"当前数据区", @"选中数据"]];
    _analysisScope.target = self; _analysisScope.action = @selector(updateAnalysisScope:);
    [analysisView addSubview:_analysisScope];
    _analysisStats = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 510, 180, 50)];
    _analysisStats.editable = NO; _analysisStats.bordered = NO; _analysisStats.drawsBackground = NO;
    _analysisStats.font = [NSFont systemFontOfSize:11]; _analysisStats.textColor = NSColor.secondaryLabelColor;
    _analysisStats.usesSingleLineMode = NO; _analysisStats.maximumNumberOfLines = 3;
    ((NSTextFieldCell *)_analysisStats.cell).wraps = YES; [analysisView addSubview:_analysisStats];
    NSButton *localButton = [NSButton buttonWithTitle:@"开始本地分析" target:self action:@selector(runLocalAnalysis:)];
    localButton.frame = NSMakeRect(16, 470, 180, 32); localButton.bezelStyle = NSBezelStyleRounded; [analysisView addSubview:localButton];
    NSBox *aiSep = [[[NSBox alloc] initWithFrame:NSMakeRect(16, 455, 180, 1)] autorelease];
    aiSep.boxType = NSBoxSeparator; [analysisView addSubview:aiSep];
    NSTextField *aiTitle = Label(@"AI 增强分析", NSMakeRect(16, 420, 180, 24));
    aiTitle.font = [NSFont boldSystemFontOfSize:14]; [analysisView addSubview:aiTitle];
    _analysisAIStatus = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 370, 180, 42)];
    _analysisAIStatus.editable = NO; _analysisAIStatus.bordered = NO; _analysisAIStatus.drawsBackground = NO;
    _analysisAIStatus.font = [NSFont systemFontOfSize:11]; _analysisAIStatus.textColor = NSColor.secondaryLabelColor;
    _analysisAIStatus.usesSingleLineMode = NO; _analysisAIStatus.maximumNumberOfLines = 2;
    ((NSTextFieldCell *)_analysisAIStatus.cell).wraps = YES; [analysisView addSubview:_analysisAIStatus];
    NSButton *aiButton = [NSButton buttonWithTitle:@"AI 深度分析" target:self action:@selector(runAIAnalysis:)];
    aiButton.frame = NSMakeRect(16, 330, 180, 32); aiButton.bezelStyle = NSBezelStyleRounded; [analysisView addSubview:aiButton];
    NSButton *settingsButton = [NSButton buttonWithTitle:@"AI 设置" target:self action:@selector(openAISettings:)];
    settingsButton.frame = NSMakeRect(16, 295, 180, 28); settingsButton.bezelStyle = NSBezelStyleRounded; [analysisView addSubview:settingsButton];
    NSScrollView *analysisScroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(16, 20, 180, 260)] autorelease];
    analysisScroll.borderType = NSBezelBorder; analysisScroll.hasVerticalScroller = YES;
    _analysisResult = [[NSTextView alloc] initWithFrame:analysisScroll.contentView.bounds];
    _analysisResult.editable = NO; _analysisResult.font = [NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular];
    _analysisResult.autoresizingMask = NSViewWidthSizable; analysisScroll.documentView = _analysisResult;
    [analysisView addSubview:analysisScroll];
    // AI 对话与本地报告共用结果区，显示最近使用的一个，另一个的内容保留。
    NSScrollView *aiScroll = [[[NSScrollView alloc] initWithFrame:analysisScroll.frame] autorelease];
    aiScroll.borderType = NSBezelBorder; aiScroll.hasVerticalScroller = YES; aiScroll.hidden = YES;
    _aiTranscript = [[NSTextView alloc] initWithFrame:aiScroll.contentView.bounds];
    _aiTranscript.editable = NO; _aiTranscript.font = [NSFont systemFontOfSize:12];
    _aiTranscript.autoresizingMask = NSViewWidthSizable; aiScroll.documentView = _aiTranscript;
    aiScroll.translatesAutoresizingMaskIntoConstraints = NO;
    [analysisView addSubview:aiScroll];
    _aiChatStatus = [_analysisAIStatus retain];
    _aiQuestion = [[NSTextField alloc] initWithFrame:NSZeroRect];
    _aiQuestion.placeholderString = @"继续提问，回车发送";
    _aiQuestion.target = self; _aiQuestion.action = @selector(aiSendMessage:);
    _aiSendButton = [[NSButton buttonWithTitle:@"发送" target:self action:@selector(aiSendMessage:)] retain];
    _aiClearButton = [[NSButton buttonWithTitle:@"新对话" target:self action:@selector(aiClearConversation:)] retain];
    NSStackView *aiTools = Row(@[settingsButton, _aiClearButton]);
    aiTools.distribution = NSStackViewDistributionFillEqually;
    NSStackView *aiInput = Row(@[_aiQuestion, _aiSendButton]);
    [_aiSendButton.widthAnchor constraintEqualToConstant:56].active = YES;
    [analysisView addSubview:aiInput];
    NSButton *databaseButton = [NSButton buttonWithTitle:@"分析数据库…" target:self action:@selector(openDatabaseAnalysis:)];
    NSButton *diagnosticButton = [NSButton buttonWithTitle:@"导出诊断包…" target:self action:@selector(exportDiagnosticBundle:)];
    NSButton *recoverButton = [NSButton buttonWithTitle:@"恢复失败批次…" target:self action:@selector(recoverFailedBatchSidecar:)];
    NSStackView *analysisHeader = [NSStackView stackViewWithViews:@[localTitle, _analysisScope, _analysisStats, localButton, databaseButton, diagnosticButton, recoverButton, aiSep, aiTitle, _analysisAIStatus, aiButton, aiTools]];
    analysisHeader.orientation = NSUserInterfaceLayoutOrientationVertical;
    analysisHeader.alignment = NSLayoutAttributeLeading;
    analysisHeader.spacing = 10;
    analysisHeader.translatesAutoresizingMaskIntoConstraints = NO;
    analysisScroll.translatesAutoresizingMaskIntoConstraints = NO;
    [analysisView addSubview:analysisHeader];
    for (NSView *item in analysisHeader.views) {
        [item.widthAnchor constraintEqualToAnchor:analysisHeader.widthAnchor].active = YES;
    }
    _analysisResult.string = @"选择分析范围后，点击“开始本地分析”。\n\nAI 增强分析默认关闭。";
    [NSLayoutConstraint activateConstraints:@[
        [analysisHeader.topAnchor constraintEqualToAnchor:analysisView.topAnchor constant:12],
        [analysisHeader.leadingAnchor constraintEqualToAnchor:analysisView.leadingAnchor constant:12],
        [analysisHeader.trailingAnchor constraintEqualToAnchor:analysisView.trailingAnchor constant:-12],
        [_analysisStats.heightAnchor constraintEqualToConstant:52],
        [_analysisAIStatus.heightAnchor constraintEqualToConstant:44],
        [aiSep.heightAnchor constraintEqualToConstant:1],
        [analysisScroll.topAnchor constraintEqualToAnchor:analysisHeader.bottomAnchor constant:12],
        [analysisScroll.leadingAnchor constraintEqualToAnchor:analysisHeader.leadingAnchor],
        [analysisScroll.trailingAnchor constraintEqualToAnchor:analysisHeader.trailingAnchor],
        [analysisScroll.bottomAnchor constraintEqualToAnchor:aiInput.topAnchor constant:-8],
        [aiScroll.topAnchor constraintEqualToAnchor:analysisScroll.topAnchor],
        [aiScroll.leadingAnchor constraintEqualToAnchor:analysisScroll.leadingAnchor],
        [aiScroll.trailingAnchor constraintEqualToAnchor:analysisScroll.trailingAnchor],
        [aiScroll.bottomAnchor constraintEqualToAnchor:analysisScroll.bottomAnchor],
        [aiInput.leadingAnchor constraintEqualToAnchor:analysisHeader.leadingAnchor],
        [aiInput.trailingAnchor constraintEqualToAnchor:analysisHeader.trailingAnchor],
        [aiInput.bottomAnchor constraintEqualToAnchor:analysisView.bottomAnchor constant:-12]
    ]];
    [self resetAIConversation:@"AI 数据分析对话"];
    [self updateAnalysisScope:nil];

    _leftPane = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 310, view.bounds.size.height)] autorelease];
    _centerPane = [[[NSView alloc] initWithFrame:NSMakeRect(310, 0, 710, view.bounds.size.height)] autorelease];
    _rightPane = [[[NSView alloc] initWithFrame:NSMakeRect(1025, 0, 255, view.bounds.size.height)] autorelease];
    _leftPane.autoresizingMask = NSViewMinYMargin;
    _centerPane.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _rightPane.autoresizingMask = NSViewMinXMargin | NSViewHeightSizable;
    [view addSubview:_leftPane]; [view addSubview:_centerPane]; [view addSubview:_rightPane];
    NSArray *legacyViews = [[view.subviews copy] autorelease];
    for (NSView *child in legacyViews) {
        if (child == _leftPane || child == _centerPane || child == _rightPane) continue;
        NSRect frame = child.frame;
        if (child == _analysisSidebar) {
            frame.origin.x -= 1025.0; [_rightPane addSubview:child];
        } else if (frame.origin.x < 310.0) {
            [_leftPane addSubview:child];
        } else {
            frame.origin.x -= 310.0; [_centerPane addSubview:child];
        }
        child.frame = frame;
    }
    // A compact form keeps mode-dependent fields in one flow, without empty slots.
    [config removeFromSuperview];
    NSStackView *portRow = Row(@[_ports, _refresh]);
    [_ports setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [_ports.widthAnchor constraintEqualToAnchor:portRow.widthAnchor constant:-64].active = YES;
    [_refresh.widthAnchor constraintEqualToConstant:56].active = YES;
    _endpointForm = Field(_endpointLabel, portRow);
    _serialForm = Column(@[FormPair(Field(baudLabel, _baud), Field(dataLabel, _data)), FormPair(Field(parityLabel, _parity), Field(stopLabel, _stop))], 12);
    _protocolField = Field(_protocolLabel, _bridgeProtocol);
    _networkForm = FormPair(_protocolField, Field(_roleLabel, _role));
    _portField = Field(_portLabel, _port);
    _addressForm = FormPair(Field(_ipLabel, _ip), _portField);
    _status.alignment = NSTextAlignmentLeft;
    _status.font = [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold];
    _status.usesSingleLineMode = YES;
    _status.maximumNumberOfLines = 1;
    _status.lineBreakMode = NSLineBreakByTruncatingTail;
    [_status.heightAnchor constraintEqualToConstant:20].active = YES;
    _connect.bezelColor = NSColor.systemBlueColor;
    _connect.controlSize = NSControlSizeLarge;
    _connectionDetail = StatusLines(2);
    _connectionDetail.textColor = NSColor.secondaryLabelColor;
    _connectionMetrics = StatusLines(4);
    _connectionMetrics.font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightRegular];
    _peerInfo = StatusLines(4);
    addressHint.stringValue = @"选择通信模式，配置参数后连接";
    addressHint.alignment = NSTextAlignmentLeft;
    _connectionCards = Column(@[
        Card(@"连接配置", @[Field(modeLabel, _mode), _endpointForm, _serialForm, _networkForm, _addressForm, _connect]),
        Card(@"连接状态", @[_status, _connectionDetail, _connectionMetrics]),
        Card(@"对端信息", @[_peerInfo]),
        Card(@"快捷操作", @[_history, addressHint])
    ], 10);
    _connectionScroll = [[[NSScrollView alloc] initWithFrame:_leftPane.bounds] autorelease];
    _connectionScroll.hasVerticalScroller = YES;
    _connectionScroll.automaticallyAdjustsContentInsets = NO;
    _connectionScroll.drawsBackground = NO;
    NSView *document = [[[NSView alloc] initWithFrame:_leftPane.bounds] autorelease];
    document.autoresizesSubviews = NO;
    _connectionCards.translatesAutoresizingMaskIntoConstraints = NO;
    [document addSubview:_connectionCards];
    _connectionWidth = [_connectionCards.widthAnchor constraintEqualToConstant:290];
    [NSLayoutConstraint activateConstraints:@[
        _connectionWidth,
        [_connectionCards.leadingAnchor constraintEqualToAnchor:document.leadingAnchor constant:10],
        [_connectionCards.topAnchor constraintEqualToAnchor:document.topAnchor constant:10]
    ]];
    _connectionScroll.documentView = document;
    [_leftPane addSubview:_connectionScroll];
    _window.contentView = view;
    view.autoresizesSubviews = NO;
    [_window setContentSize:NSMakeSize(1280, 820)];
    PinRow(_filterRow, _centerPane, 60);
    [self layoutMainPanes];

    if (getenv("COMMBOX_LAYOUT_CHECK_DIR")) {
        exit(RunLayoutChecks(self, [NSString stringWithUTF8String:getenv("COMMBOX_LAYOUT_CHECK_DIR")]));
    }
    [_window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
    [self modeChanged:nil];
    [self refreshStats:nil];
    [self startStatsTimer];
    [self reloadHistory];
    [self refreshSendHistory];
    [self refreshFavorites];
    char *database = GoDatabaseInfo();
    NSString *databaseInfo = [NSString stringWithUTF8String:database ?: ""]; free(database);
    if ([databaseInfo hasPrefix:@"错误:"]) [self alert:databaseInfo];
    else [self appendText:[NSString stringWithFormat:@"[SQLite 数据目录：%@]\n", databaseInfo]];

    // 启动时静默检查更新(默认开启),只有确实有新版本才弹窗;网络问题不打扰。
    // 让出启动阶段:端口枚举、SQLite 打开都在这几秒里。
    if (GoAutoUpdateEnabled()) {
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)),
            dispatch_get_main_queue(), ^{ [self runUpdateCheck:NO]; });
    }
}

- (void)windowDidResize:(NSNotification *)notification {
    if ([notification object] != _window) return;
    [self layoutMainPanes];
}

- (void)layoutMainPanes {
    if (!_leftPane) return;
    CGFloat width = _window.contentView.bounds.size.width;
    CGFloat height = _window.contentView.bounds.size.height;
    if (width < 1280) _analysisVisible = NO;
    _rightPane.hidden = !_analysisVisible;
    CGFloat rightX = width - (_analysisVisible ? 255.0 : 0);
    CGFloat centerWidth = MAX(710.0, rightX - 315.0);
    _leftPane.frame = NSMakeRect(0, 0, 310, height);
    _centerPane.frame = NSMakeRect(310, 0, centerWidth, height);
    _rightPane.frame = NSMakeRect(rightX, 0, 255, height);
    _dataView.frame = NSMakeRect(10, 204, centerWidth - 10, height - 294);
    _sendView.frame = NSMakeRect(10, 8, centerWidth - 10, 190);
    _sendBackground.frame = NSMakeRect(0, 0, centerWidth, 200);
    _horizontalSeparator.frame = NSMakeRect(0, 200, centerWidth, 1);
    _analysisSidebar.frame = NSMakeRect(20, 20, 215, height - 40);
    [self layoutConnectionPane];
}

- (void)layoutConnectionPane {
    if (!_connectionScroll) return;
    _connectionScroll.frame = _leftPane.bounds;
    CGFloat width = _connectionScroll.contentSize.width;
    _connectionWidth.constant = width - 20;
    [_connectionScroll.documentView layoutSubtreeIfNeeded];
    CGFloat cardHeight = _connectionCards.fittingSize.height;
    CGFloat height = MAX(_connectionScroll.contentSize.height, cardHeight + 20);
    _connectionScroll.documentView.frame = NSMakeRect(0, 0, width, height);
    [_connectionScroll.documentView layoutSubtreeIfNeeded];
    [_connectionScroll.documentView scrollPoint:NSMakePoint(0, height)];
}

- (NSArray *)toolbarAllowedItemIdentifiers:(NSToolbar *)toolbar {
    return @[@"new", @"clear", @"export", @"analysis", @"database", NSToolbarFlexibleSpaceItemIdentifier, NSToolbarSpaceItemIdentifier];
}

- (NSArray *)toolbarDefaultItemIdentifiers:(NSToolbar *)toolbar {
    return @[@"new", NSToolbarSpaceItemIdentifier, @"clear", @"export", NSToolbarFlexibleSpaceItemIdentifier, @"analysis", @"database"];
}

- (NSToolbarItem *)toolbar:(NSToolbar *)toolbar itemForItemIdentifier:(NSString *)identifier willBeInsertedIntoToolbar:(BOOL)flag {
    NSString *label = nil;
    NSString *imageName = nil;
    SEL action = NULL;
    if ([identifier isEqualToString:@"new"]) { label = @"新建"; imageName = NSImageNameAddTemplate; action = @selector(newInstance:); }
    else if ([identifier isEqualToString:@"clear"]) { label = @"清空"; imageName = NSImageNameRemoveTemplate; action = @selector(clear:); }
    else if ([identifier isEqualToString:@"export"]) { label = @"导出"; imageName = NSImageNameShareTemplate; action = @selector(exportLog:); }
    else if ([identifier isEqualToString:@"analysis"]) { label = @"分析中心"; imageName = NSImageNameAdvanced; action = @selector(toggleAnalysisCenter:); }
    else if ([identifier isEqualToString:@"database"]) { label = @"数据库分析"; imageName = NSImageNameFolder; action = @selector(openDatabaseAnalysis:); }
    else return nil;
    NSToolbarItem *item = [[[NSToolbarItem alloc] initWithItemIdentifier:identifier] autorelease];
    item.label = label; item.paletteLabel = label; item.toolTip = label;
    item.image = [NSImage imageNamed:imageName];
    item.target = self; item.action = action;
    return item;
}

- (void)buildMenu {
    NSMenu *mainMenu = [[[NSMenu alloc] init] autorelease];

    NSMenu *appMenu = [[[NSMenu alloc] init] autorelease];
    Item(appMenu, @"隐藏", @selector(hide:), @"h", NSEventModifierFlagCommand);
    [appMenu addItem:[NSMenuItem separatorItem]];
    Item(appMenu, @"退出", @selector(terminate:), @"q", NSEventModifierFlagCommand);
    Submenu(mainMenu, @"", appMenu);

    NSMenu *actionMenu = [[[NSMenu alloc] initWithTitle:@"操作"] autorelease];
    Item(actionMenu, @"新建实例", @selector(newInstance:), @"n", NSEventModifierFlagCommand);
    Item(actionMenu, @"连接 / 断开", @selector(toggleConnect:), @"l", NSEventModifierFlagCommand);
    Item(actionMenu, @"发送一次", @selector(send:), @"\r", NSEventModifierFlagCommand);
    Item(actionMenu, @"定时发送开关", @selector(toggleTimer:), @"t", NSEventModifierFlagCommand);
    Item(actionMenu, @"刷新串口", @selector(refresh:), @"r", NSEventModifierFlagCommand);
    Item(actionMenu, @"虚拟串口映射", @selector(openVSerialManager:), @"v", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"连接管理", @selector(openConnectionsManager:), @"c", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"HTTP 工作区", @selector(openHTTPWorkspace:), @"u", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"工具箱", @selector(openToolbox:), @"b", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"AI 增强分析设置", @selector(openAISettings:), @"i", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"打开 AI 对话", @selector(aiFollowUp:), @"k", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(actionMenu, @"打开 AI 存档目录", @selector(openAIArchiveFolder:), @"", 0);
    Submenu(mainMenu, @"操作", actionMenu);

    NSMenu *editMenu = [[[NSMenu alloc] initWithTitle:@"编辑"] autorelease];
    Item(editMenu, @"剪切", @selector(cut:), @"x", NSEventModifierFlagCommand);
    Item(editMenu, @"复制", @selector(copy:), @"c", NSEventModifierFlagCommand);
    Item(editMenu, @"粘贴", @selector(paste:), @"v", NSEventModifierFlagCommand);
    Item(editMenu, @"全选", @selector(selectAll:), @"a", NSEventModifierFlagCommand);
    Submenu(mainMenu, @"编辑", editMenu);

    NSMenu *viewMenu = [[[NSMenu alloc] initWithTitle:@"视图"] autorelease];
    Item(viewMenu, @"打开数据库目录", @selector(revealDatabase:), @"d", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(viewMenu, @"清空接收区", @selector(clear:), @"k", NSEventModifierFlagCommand);
    Item(viewMenu, @"导出接收数据", @selector(exportLog:), @"e", NSEventModifierFlagCommand);
    Item(viewMenu, @"ASCII 列开关", @selector(toggleHexView:), @"h", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Item(viewMenu, @"监控窗口", @selector(openMonitor:), @"m", NSEventModifierFlagCommand | NSEventModifierFlagShift);
    Submenu(mainMenu, @"视图", viewMenu);

    NSMenu *helpMenu = [[[NSMenu alloc] initWithTitle:@"帮助"] autorelease];
    Item(helpMenu, @"完整使用手册", @selector(openUserManual:), @"", 0);
    Item(helpMenu, @"检查更新", @selector(checkUpdate:), @"", 0);
    _autoUpdateItem = [helpMenu addItemWithTitle:@"启动时自动检查更新" action:@selector(toggleAutoUpdate:) keyEquivalent:@""];
    _autoUpdateItem.state = GoAutoUpdateEnabled() ? NSControlStateValueOn : NSControlStateValueOff;
    [helpMenu addItem:[NSMenuItem separatorItem]];
    Item(helpMenu, @"访问项目主页", @selector(openReleasesPage:), @"", 0);
    Submenu(mainMenu, @"帮助", helpMenu);

    NSApp.mainMenu = mainMenu;
}

- (void)toggleAutoUpdate:(id)sender {
    BOOL on = _autoUpdateItem.state != NSControlStateValueOn;
    _autoUpdateItem.state = on ? NSControlStateValueOn : NSControlStateValueOff;
    GoSetAutoUpdate(on ? 1 : 0);
}

- (void)openReleasesPage:(id)sender {
    char *page = GoReleasesPage();
    NSString *url = [NSString stringWithUTF8String:page ?: ""]; free(page);
    if (url.length) [[NSWorkspace sharedWorkspace] openURL:[NSURL URLWithString:url]];
}

- (void)openUserManual:(id)sender {
    NSString *path = [[NSBundle mainBundle] pathForResource:@"CommBox使用手册" ofType:@"md"];
    if (!path || ![[NSWorkspace sharedWorkspace] openFile:path withApplication:@"TextEdit"]) {
        [self alert:@"无法打开离线手册，请使用完整的 CommBox 安装包。"];
    }
}

// checkUpdate: 手动检查:无论结果如何都给反馈。后台查、主线程弹窗。
- (void)checkUpdate:(id)sender {
    [self runUpdateCheck:YES];
}

// runUpdateCheck: manual 为真时即使已是最新/出错也弹窗;自动检查只在有新版本时打扰。
- (void)runUpdateCheck:(BOOL)manual {
    if (_checkingUpdate) return;
    if (_updateSheet) { // 正在下载时再查只会弹出一个点了也没用的"下载"按钮
        if (manual) [self alert:@"正在下载更新,请等待完成或先取消。"];
        return;
    }
    _checkingUpdate = YES;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
        char *raw = GoCheckUpdate();
        NSData *data = [[NSData alloc] initWithBytes:(raw ?: "{}") length:(raw ? strlen(raw) : 2)];
        free(raw);
        NSDictionary *info = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        [data release];
        NSDictionary *parsed = [info isKindOfClass:[NSDictionary class]] ? info : @{};
        dispatch_async(dispatch_get_main_queue(), ^{
            _checkingUpdate = NO;
            [self presentUpdateResult:parsed manual:manual];
        });
    });
}

- (void)presentUpdateResult:(NSDictionary *)info manual:(BOOL)manual {
    BOOL ok = [info[@"ok"] boolValue];
    if (!ok) {
        if (!manual) return; // 自动检查失败只是网络问题,不打扰
        NSString *err = info[@"error"] ?: @"未知错误";
        NSAlert *a = [[[NSAlert alloc] init] autorelease];
        a.messageText = @"检查更新失败";
        a.informativeText = [NSString stringWithFormat:@"%@\n\n可手动访问发布页查看最新版本。", err];
        [a addButtonWithTitle:@"打开发布页"];
        [a addButtonWithTitle:@"关闭"];
        if ([a runModal] == NSAlertFirstButtonReturn) [self openReleasesPage:nil];
        return;
    }
    BOOL newer = [info[@"newer"] boolValue];
    NSString *current = info[@"current"] ?: @"";
    // 自动检查只在新版本带了 macOS 安装包时打扰;只发 Windows 的版本静默跳过。
    if (!manual && ![info[@"autoPrompt"] boolValue]) return;
    if (!newer) {
        if (!manual) return;
        [self alert:[NSString stringWithFormat:@"已是最新版本 v%@。", current]];
        return;
    }

    NSString *version = info[@"version"] ?: @"";
    NSString *name = info[@"name"] ?: @"";
    NSString *notes = info[@"notes"] ?: @"";
    if (!notes.length) notes = @"（本次发布没有填写说明）";
    BOOL hasAsset = [info[@"hasAsset"] boolValue];
    NSString *assetName = info[@"assetName"] ?: @"";
    NSString *assetSize = info[@"assetSizeText"] ?: @"";

    NSAlert *a = [[[NSAlert alloc] init] autorelease];
    a.messageText = [NSString stringWithFormat:@"发现新版本 v%@（当前 v%@）", version, current];
    NSString *detail = name;
    if (hasAsset) detail = [NSString stringWithFormat:@"%@\n\n安装包:%@（%@）", name, assetName, assetSize];
    a.informativeText = detail;

    // 发布说明放进可滚动的只读文本框,长说明也不撑破弹窗。
    NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, 460, 220)] autorelease];
    scroll.hasVerticalScroller = YES;
    scroll.borderType = NSBezelBorder;
    NSTextView *tv = [[[NSTextView alloc] initWithFrame:scroll.bounds] autorelease];
    tv.editable = NO;
    tv.string = notes;
    tv.textContainerInset = NSMakeSize(6, 6);
    scroll.documentView = tv;
    a.accessoryView = scroll;

    if (hasAsset) [a addButtonWithTitle:@"下载并打开"];
    [a addButtonWithTitle:@"打开发布页"];
    [a addButtonWithTitle:@"取消"];
    NSModalResponse resp = [a runModal];
    if (hasAsset && resp == NSAlertFirstButtonReturn) {
        [self startUpdateDownload];
    } else if (resp == (hasAsset ? NSAlertSecondButtonReturn : NSAlertFirstButtonReturn)) {
        [self openReleasesPage:nil];
    }
}

// startUpdateDownload 弹出带进度条和取消按钮的 sheet,后台下载,完成后收尾。
- (void)startUpdateDownload {
    // 进度 sheet 只挡主窗口不挡菜单,下载中再次触发时不另起一次。
    if (_updateSheet) return;
    _updateTotal = 0;
    NSWindow *sheet = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 420, 130)
        styleMask:NSWindowStyleMaskTitled backing:NSBackingStoreBuffered defer:NO];
    NSView *content = sheet.contentView;

    _updateStatus = [NSTextField labelWithString:@"正在下载…"];
    _updateStatus.frame = NSMakeRect(20, 82, 380, 20);
    [content addSubview:_updateStatus];

    _updateBar = [[[NSProgressIndicator alloc] initWithFrame:NSMakeRect(20, 54, 380, 20)] autorelease];
    _updateBar.indeterminate = YES;
    _updateBar.style = NSProgressIndicatorStyleBar;
    [_updateBar startAnimation:nil];
    [content addSubview:_updateBar];

    NSButton *cancel = [NSButton buttonWithTitle:@"取消" target:self action:@selector(cancelUpdateDownload:)];
    cancel.frame = NSMakeRect(320, 14, 80, 28);
    [content addSubview:cancel];

    _updateSheet = sheet;
    [_window beginSheet:sheet completionHandler:^(NSModalResponse r) {}];

    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
        char *raw = GoDownloadUpdate();
        NSData *data = [[NSData alloc] initWithBytes:(raw ?: "{}") length:(raw ? strlen(raw) : 2)];
        free(raw);
        NSDictionary *res = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        [data release];
        dispatch_async(dispatch_get_main_queue(), ^{
            [self finishUpdateDownload:([res isKindOfClass:[NSDictionary class]] ? res : @{})];
        });
    });
}

- (void)cancelUpdateDownload:(id)sender {
    GoCancelUpdateDownload();
    if (_updateStatus) _updateStatus.stringValue = @"正在取消…";
}

- (void)updateDownloadProgress:(long long)done total:(long long)total {
    if (!_updateBar || !_updateStatus) return;
    if (total > 0) {
        if (_updateBar.indeterminate) {
            [_updateBar stopAnimation:nil];
            _updateBar.indeterminate = NO;
            _updateBar.minValue = 0;
            _updateBar.maxValue = 100;
        }
        _updateBar.doubleValue = (double)done * 100.0 / (double)total;
        _updateStatus.stringValue = [NSString stringWithFormat:@"正在下载… %@ / %@（%lld%%）",
            humanBytes(done), humanBytes(total), done * 100 / total];
    } else {
        _updateStatus.stringValue = [NSString stringWithFormat:@"正在下载… %@", humanBytes(done)];
    }
}

- (void)finishUpdateDownload:(NSDictionary *)res {
    if (_updateSheet) {
        [_window endSheet:_updateSheet];
        [_updateSheet orderOut:nil];
        [_updateSheet release];
        _updateSheet = nil;
    }
    _updateBar = nil;
    _updateStatus = nil;

    if ([res[@"canceled"] boolValue]) return; // 用户主动取消,不当作失败弹窗
    if (![res[@"ok"] boolValue]) {
        NSString *err = res[@"error"] ?: @"下载失败";
        [self alert:[NSString stringWithFormat:@"更新失败:%@", err]];
        return;
    }
    NSString *path = res[@"path"] ?: @"";
    if ([res[@"opened"] boolValue]) {
        [self alert:@"安装包已下载并打开。请在弹出的窗口中把 CommBox 拖入 Applications 覆盖旧版本,然后重新打开。"];
    } else {
        [self alert:[NSString stringWithFormat:@"安装包已下载到:\n%@\n\n请双击打开后把 CommBox 拖入 Applications。", path]];
    }
}

- (void)openAISettings:(id)sender {
    if (!_aiSettingsWindow) {
        _aiSettingsWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 480, 250)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable
            backing:NSBackingStoreBuffered defer:NO];
        _aiSettingsWindow.title = @"AI 增强分析";
        _aiSettingsWindow.releasedWhenClosed = NO;
        NSView *v = _aiSettingsWindow.contentView;
        _aiEnabledButton = [NSButton checkboxWithTitle:@"启用 DeepSeek（默认关闭）" target:self action:@selector(aiEnabledChanged:)];
        _aiEnabledButton.frame = NSMakeRect(24, 198, 260, 26); [v addSubview:_aiEnabledButton];
        [v addSubview:Label(@"API Base URL", NSMakeRect(24, 158, 100, 22))];
        _aiBaseURL = [[NSTextField alloc] initWithFrame:NSMakeRect(130, 154, 320, 28)]; [v addSubview:_aiBaseURL];
        [v addSubview:Label(@"模型", NSMakeRect(24, 118, 100, 22))];
        _aiModel = [[NSTextField alloc] initWithFrame:NSMakeRect(130, 114, 320, 28)]; [v addSubview:_aiModel];
        [v addSubview:Label(@"API Key", NSMakeRect(24, 78, 100, 22))];
        _aiKey = [[NSSecureTextField alloc] initWithFrame:NSMakeRect(130, 74, 320, 28)]; _aiKey.placeholderString = @"sk-..."; [v addSubview:_aiKey];
        _aiKeyHint = Label(@"", NSMakeRect(24, 42, 420, 22)); _aiKeyHint.textColor = NSColor.secondaryLabelColor; [v addSubview:_aiKeyHint];
        NSButton *save = [NSButton buttonWithTitle:@"保存" target:self action:@selector(saveAISettings:)]; save.frame = NSMakeRect(370, 12, 80, 28); [v addSubview:save];
        [_aiSettingsWindow center];
    }
    // 每次打开都重新读取已保存设置，避免复用窗口时显示旧状态。
    char *enabledRaw = GoGetAISetting((char *)"deepseek.enabled"); BOOL savedEnabled = [[NSString stringWithUTF8String:enabledRaw ?: ""] isEqualToString:@"true"]; free(enabledRaw);
    char *keyRaw = GoGetAISetting((char *)"deepseek.api_key"); NSString *savedKey = [NSString stringWithUTF8String:keyRaw ?: ""]; BOOL hasKey = savedKey.length > 0; free(keyRaw);
    char *baseURLRaw = GoGetAISetting((char *)"deepseek.base_url"); NSString *savedURL = [NSString stringWithUTF8String:baseURLRaw ?: ""]; free(baseURLRaw);
    char *modelRaw = GoGetAISetting((char *)"deepseek.model"); NSString *savedModel = [NSString stringWithUTF8String:modelRaw ?: ""]; free(modelRaw);
    _aiEnabledButton.state = savedEnabled ? NSControlStateValueOn : NSControlStateValueOff;
    _aiEnabled = savedEnabled;
    _aiBaseURL.stringValue = savedURL.length ? savedURL : @"https://api.deepseek.com";
    _aiModel.stringValue = savedModel.length ? savedModel : @"deepseek-chat";
    _aiKey.stringValue = savedKey;
    _aiKeyHint.stringValue = hasKey ? @"Key 已保存（掩码显示），存于本地 SQLite；未启用时不会发起网络请求。" : @"Key 为空；填写后保存仅写入本地 SQLite，不会自动调用。";
    [_aiSettingsWindow makeKeyAndOrderFront:nil];
}

- (void)aiEnabledChanged:(NSButton *)sender { _aiEnabled = sender.state == NSControlStateValueOn; }

- (void)saveAISettings:(id)sender {
    NSString *baseURL = [_aiBaseURL.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSString *model = [_aiModel.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSURL *url = [NSURL URLWithString:baseURL];
    if (!url || !url.host.length || !([url.scheme.lowercaseString isEqualToString:@"http"] || [url.scheme.lowercaseString isEqualToString:@"https"])) { [self alert:@"API Base URL 无效，请使用 http:// 或 https:// 地址"]; return; }
    if (!model.length) { [self alert:@"模型不能为空"]; return; }
    char *error = GoSetAISetting((char *)"deepseek.enabled", (char *)(_aiEnabled ? "true" : "false"));
    if (strlen(error ?: "") > 0) { NSString *message = [NSString stringWithUTF8String:error]; free(error); [self alert:message]; return; } free(error);
    error = GoSetAISetting((char *)"deepseek.base_url", (char *)baseURL.UTF8String); free(error);
    error = GoSetAISetting((char *)"deepseek.model", (char *)model.UTF8String); free(error);
    NSString *trimmedKey = [_aiKey.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if ([trimmedKey rangeOfCharacterFromSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]].location != NSNotFound) {
        [self alert:@"API Key 不能包含空格或换行，请重新粘贴"]; return;
    }
    // 保留最后一次内容：始终写入当前字段值（含清空），并回填规范化后的明文。
    error = GoSetAISetting((char *)"deepseek.api_key", (char *)trimmedKey.UTF8String); free(error);
    _aiKey.stringValue = trimmedKey;
    [self appendText:@"[AI 设置已保存到本地 SQLite；DeepSeek 仅在用户主动分析时调用]\n"];
    [_aiSettingsWindow orderOut:nil];
}

- (NSArray *)analysisPackets {
    if ([_analysisScope.titleOfSelectedItem isEqualToString:@"选中数据"]) {
        NSMutableArray *selected = [NSMutableArray array];
        [_dataTable.selectedRowIndexes enumerateIndexesUsingBlock:^(NSUInteger idx, BOOL *stop) {
            [selected addObject:_visiblePackets[idx]];
        }];
        return selected;
    }
    return _visiblePackets;
}

- (void)updateAnalysisScope:(id)sender {
    NSArray *packets = [self analysisPackets];
    NSInteger rx = 0, tx = 0, bytes = 0;
    for (NSDictionary *p in packets) {
        if ([p[@"dir"] isEqualToString:@"RX"]) rx++; else if ([p[@"dir"] isEqualToString:@"TX"]) tx++;
        bytes += [p[@"rawLen"] integerValue];
    }
    _analysisStats.stringValue = [NSString stringWithFormat:@"记录：%ld · %ld B\nRX：%ld · TX：%ld\n范围：%@",
        (long)packets.count, (long)bytes, (long)rx, (long)tx, _analysisScope.titleOfSelectedItem];
    char *enabled = GoGetAISetting((char *)"deepseek.enabled");
    char *key = GoGetAISetting((char *)"deepseek.api_key");
    BOOL ready = strcmp(enabled ?: "", "true") == 0 && strlen(key ?: "") > 0;
    // 这一行同时是 AI 对话状态，回答中不覆盖。
    if (!_aiBusy) _analysisAIStatus.stringValue = ready ? @"AI 状态：可用（点击即发送所选范围）" : (strcmp(enabled ?: "", "true") == 0 ? @"AI 状态：Key 未配置" : @"AI 状态：未启用，本地分析可用");
    free(enabled); free(key);
}

- (void)openAnalysisCenter:(id)sender {
    _analysisVisible = YES;
    if (_window.contentView.bounds.size.width < 1280) [_window setContentSize:NSMakeSize(1280, _window.contentView.bounds.size.height)];
    [self layoutMainPanes];
    [self updateAnalysisScope:nil];
    [_window makeKeyAndOrderFront:nil];
    [_window makeFirstResponder:_analysisScope];
}

- (void)toggleAnalysisCenter:(id)sender {
    if (!_analysisVisible) { [self openAnalysisCenter:sender]; return; }
    _analysisVisible = NO;
    [self layoutMainPanes];
}

- (NSAlert *)databaseAnalysisDialog:(NSArray *)files {
    NSAlert *dialog = [[[NSAlert alloc] init] autorelease];
    dialog.messageText = @"分析数据库中的通信数据";
    dialog.informativeText = @"合并只读查询所选捕获文件，不上传数据。最近条数为所有文件合计上限，最高 100 万；负载最多 8 MiB，详细展开最多 20 条，省略数量会明确提示。";
    [dialog addButtonWithTitle:@"开始本地分析"];
    [dialog addButtonWithTitle:@"取消"];
    DatabaseFilePicker *database = [[[DatabaseFilePicker alloc] initWithFilenames:files] autorelease];
    [database.heightAnchor constraintEqualToConstant:104].active = YES;
    NSButton *allFiles = [NSButton buttonWithTitle:@"全选文件" target:database.documentView action:@selector(selectAll:)];
    NSButton *noFiles = [NSButton buttonWithTitle:@"取消选择" target:database.documentView action:@selector(deselectAll:)];
    NSDatePicker *start = [[[NSDatePicker alloc] initWithFrame:NSZeroRect] autorelease];
    NSDatePicker *end = [[[NSDatePicker alloc] initWithFrame:NSZeroRect] autorelease];
    for (NSDatePicker *picker in @[start, end]) {
        picker.datePickerStyle = NSDatePickerStyleTextFieldAndStepper;
        picker.datePickerElements = NSDatePickerElementFlagYearMonthDay | NSDatePickerElementFlagHourMinuteSecond;
        picker.timeZone = NSTimeZone.localTimeZone;
    }
    start.dateValue = [NSDate dateWithTimeIntervalSinceNow:-86400]; start.tag = 102;
    end.dateValue = [NSDate date]; end.tag = 103;
    NSPopUpButton *direction = [[[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO] autorelease];
    [direction addItemsWithTitles:@[@"全部方向", @"RX", @"TX"]]; direction.tag = 104;
    NSPopUpButton *count = [[[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO] autorelease];
    for (NSNumber *limit in @[@100, @500, @2000, @10000, @100000, @1000000]) {
        [count addItemWithTitle:[NSString stringWithFormat:@"最近 %@ 条", limit]];
        count.lastItem.representedObject = limit;
    }
    count.tag = 105;
    NSStackView *form = Column(@[
        Field(Label(@"数据库文件（⌘ / Shift 多选）", NSZeroRect), database),
        Row(@[allFiles, noFiles]),
        Field(Label(@"开始时间（本地时间）", NSZeroRect), start),
        Field(Label(@"结束时间（本地时间）", NSZeroRect), end),
        FormPair(Field(Label(@"方向", NSZeroRect), direction), Field(Label(@"最近条数（所选文件合计）", NSZeroRect), count))
    ], 12);
    [form.widthAnchor constraintEqualToConstant:420].active = YES;
    // NSAlert sizes its accessory host from the frame before running Auto Layout.
    form.frame = NSMakeRect(0, 0, 420, form.fittingSize.height);
    dialog.accessoryView = form;
    return dialog;
}

- (void)openDatabaseAnalysis:(id)sender {
    if (_databaseBusy) { [self alert:@"数据库正在本地分析，请稍候。\n查询最多等待 30 秒。"] ; return; }
    char *raw = GoListAnalysisDatabases();
    NSString *json = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    NSDictionary *result = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    if (![result isKindOfClass:[NSDictionary class]]) result = @{@"error": @"数据库列表返回结果无效"};
    if (!result || [result[@"error"] length]) { [self alert:result[@"error"] ?: @"无法读取数据库列表"]; return; }
    NSArray *files = result[@"files"];
    if (!files.count) { [self alert:@"尚无通信数据库。请先建立连接并收发数据。"] ; return; }
    NSAlert *dialog = [self databaseAnalysisDialog:files];
    [dialog beginSheetModalForWindow:_window completionHandler:^(NSModalResponse response) {
        if (response != NSAlertFirstButtonReturn) return;
        NSView *form = dialog.accessoryView;
        NSDatePicker *start = (NSDatePicker *)[form viewWithTag:102];
        NSDatePicker *end = (NSDatePicker *)[form viewWithTag:103];
        if ([start.dateValue compare:end.dateValue] == NSOrderedDescending) { [self alert:@"开始时间不能晚于结束时间"]; return; }
        NSArray *filenames = [(DatabaseFilePicker *)[form viewWithTag:101] selectedFilenames];
        if (!filenames.count) { [self alert:@"请至少选择一个数据库文件"]; return; }
        NSData *fileData = [NSJSONSerialization dataWithJSONObject:filenames options:0 error:nil];
        NSString *filesJSON = [[[NSString alloc] initWithData:fileData encoding:NSUTF8StringEncoding] autorelease];
        NSInteger directionIndex = [(NSPopUpButton *)[form viewWithTag:104] indexOfSelectedItem];
        NSString *direction = @[@"ALL", @"RX", @"TX"][directionIndex];
        int limit = [[(NSPopUpButton *)[form viewWithTag:105] selectedItem].representedObject intValue];
        NSISO8601DateFormatter *formatter = [[[NSISO8601DateFormatter alloc] init] autorelease];
        NSString *from = [formatter stringFromDate:start.dateValue];
        NSString *to = [formatter stringFromDate:end.dateValue];
        _databaseBusy = YES;
        [self openAnalysisCenter:nil];
        [self showAnalysisText:@"正在只读查询数据库并进行本地分析……\n通信与定时发送不受影响。"];
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
            char *report = GoAnalyzeDatabases((char *)filesJSON.UTF8String, (char *)from.UTF8String, (char *)to.UTF8String, (char *)direction.UTF8String, limit);
            NSString *text = [[NSString alloc] initWithUTF8String:report ?: "数据库分析失败"]; free(report);
            dispatch_async(dispatch_get_main_queue(), ^{
                _databaseBusy = NO;
                [self showAnalysisText:text];
                // 记住这份数据库报告，供“AI 深度分析”直接对数据库数据分析。
                [_lastDatabaseReport release];
                _lastDatabaseReport = [text retain];
                [text release];
            });
        });
    }];
}

- (void)exportDiagnosticBundle:(id)sender {
    if (_databaseBusy) { [self alert:@"数据库分析或诊断包导出正在进行，请稍候。"]; return; }
    NSSavePanel *panel = [NSSavePanel savePanel];
    NSDateFormatter *formatter = [[[NSDateFormatter alloc] init] autorelease];
    formatter.dateFormat = @"yyyyMMdd-HHmmss";
    panel.nameFieldStringValue = [NSString stringWithFormat:@"CommBox-Diagnostic-%@.zip", [formatter stringFromDate:[NSDate date]]];
    panel.allowedFileTypes = @[@"zip"];
    [panel beginSheetModalForWindow:_window completionHandler:^(NSModalResponse response) {
        if (response != NSModalResponseOK) return;
        NSString *path = [panel.URL.path copy];
        _databaseBusy = YES;
        [self showAnalysisText:@"正在生成 SQLite v1.6 诊断包……\n默认不包含原始报文、设备地址、用户设置或凭据。"];
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
            char *raw = GoExportDiagnosticBundle((char *)path.UTF8String);
            NSString *json = [[NSString alloc] initWithUTF8String:raw ?: "{\"error\":\"诊断包导出失败\"}"];
            free(raw);
            NSDictionary *result = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
            if (![result isKindOfClass:[NSDictionary class]]) result = @{@"error": @"诊断包返回结果无效"};
            [json release];
            dispatch_async(dispatch_get_main_queue(), ^{
                _databaseBusy = NO;
                NSString *error = result[@"error"];
                if (error.length) {
                    [self alert:[@"诊断包导出失败：" stringByAppendingString:error]];
                    [self showAnalysisText:@"诊断包导出失败。"];
                } else {
                    unsigned long long size = [result[@"size_bytes"] unsignedLongLongValue];
                    NSArray *warnings = result[@"warnings"] ?: @[];
                    NSString *message = [NSString stringWithFormat:@"诊断包已导出\n路径：%@\n大小：%.2f MiB\n分卷：%@ 个\n失败批次：%@ 个\n警告：%@ 项\n\n诊断包不包含原始通信载荷、设备目标地址或凭据。", path, (double)size / (1024.0 * 1024.0), result[@"volume_count"] ?: @0, result[@"failed_batch_count"] ?: @0, @(warnings.count)];
                    [self showAnalysisText:message];
                }
                [path release];
            });
        });
    }];
}


- (void)recoverFailedBatchSidecar:(id)sender {
    if (_databaseBusy) { [self alert:@"数据库分析或诊断包导出正在进行，请稍候。"]; return; }
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    panel.title = @"选择 CommBox 失败批次文件";
    panel.message = @"选择当前 SQLite 数据目录中的 commbox-failed-batch-*.json 文件。";
    panel.canChooseFiles = YES;
    panel.canChooseDirectories = NO;
    panel.allowsMultipleSelection = NO;
    panel.allowedFileTypes = @[@"json"];
    char *dirRaw = GoDatabaseInfo();
    NSString *dataDir = [NSString stringWithUTF8String:dirRaw ?: ""];
    free(dirRaw);
    if (dataDir.length) panel.directoryURL = [NSURL fileURLWithPath:dataDir isDirectory:YES];
    [panel beginSheetModalForWindow:_window completionHandler:^(NSModalResponse response) {
        if (response != NSModalResponseOK) return;
        NSString *path = [panel.URL.path copy];
        NSAlert *confirm = [[[NSAlert alloc] init] autorelease];
        confirm.alertStyle = NSAlertStyleWarning;
        confirm.messageText = @"确认恢复失败批次？";
        confirm.informativeText = @"恢复前会校验完整分卷链，并在所有分卷中核对 event_uid。已提交且内容一致的事件会跳过，只补入缺失事件；不会盲目重放，原始 sidecar 会保留用于审计。";
        [confirm addButtonWithTitle:@"恢复"];
        [confirm addButtonWithTitle:@"取消"];
        if ([confirm runModal] != NSAlertFirstButtonReturn) { [path release]; return; }

        _databaseBusy = YES;
        [self showAnalysisText:@"正在校验分卷链并恢复失败批次……\n只补入全卷核对后确认缺失的事件。"];
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
            char *raw = GoRecoverFailedBatchSidecar((char *)path.UTF8String);
            NSString *json = [[NSString alloc] initWithUTF8String:raw ?: "{\"error\":\"失败批次恢复失败\"}"];
            free(raw);
            NSDictionary *result = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
            if (![result isKindOfClass:[NSDictionary class]]) result = @{@"error": @"失败批次恢复返回结果无效"};
            [json release];
            dispatch_async(dispatch_get_main_queue(), ^{
                _databaseBusy = NO;
                NSString *error = result[@"error"];
                if (error.length) {
                    [self alert:[@"失败批次恢复未完成：" stringByAppendingString:error]];
                    [self showAnalysisText:@"失败批次恢复未完成。原始 sidecar 已保留，可以排查后重试。"];
                } else {
                    NSDictionary *recovery = result[@"result"] ?: @{};
                    NSString *message = [NSString stringWithFormat:
                        @"失败批次恢复完成\n总事件：%@ 条\n已核对存在：%@ 条\n本次补入：%@ 条\n目标分卷：%@\n\n原始 sidecar 已保留。重复执行会先核对 event_uid，不会重复累计。",
                        recovery[@"total_events"] ?: @0,
                        recovery[@"already_present_events"] ?: @0,
                        recovery[@"recovered_events"] ?: @0,
                        recovery[@"target_volume_id"] ?: @"未知"];
                    [self showAnalysisText:message];
                }
                [path release];
            });
        });
    }];
}

- (void)runLocalAnalysis:(id)sender {
    [self updateAnalysisScope:nil];
    NSArray *packets = [self analysisPackets];
    if (!packets.count) { [self showAnalysisText:@"没有可分析的数据。"]; return; }
    NSMutableString *report = [NSMutableString stringWithFormat:@"范围统计\n%@\n\n详细报文分析\n", _analysisStats.stringValue];
    NSUInteger limit = MIN((NSUInteger)20, packets.count);
    for (NSUInteger i = 0; i < limit; i++) {
        NSDictionary *p = packets[i];
        char *raw = GoAnalyzePacket((char *)[_mode.titleOfSelectedItem UTF8String], (char *)[p[@"hex"] UTF8String]);
        [report appendFormat:@"\n[%lu] %@ %@ %@\nHEX：%@\n%@\n", (unsigned long)(i + 1), p[@"ts"] ?: @"", p[@"dir"] ?: @"", p[@"len"] ?: @"", p[@"hex"] ?: @"", [NSString stringWithUTF8String:raw ?: "分析失败"]];
        free(raw);
    }
    if (packets.count > limit) [report appendFormat:@"\n其余 %ld 条未展开，范围统计仍包含全部数据。", (long)(packets.count - limit)];
    [self showAnalysisText:report];
}

// connectionInfoLine 返回当前连接的诊断上下文（模式 + IP:端口 + 对端），未连接时返回空串。
- (NSString *)connectionInfoLine {
    char *raw = GoStats();
    NSString *json = [NSString stringWithUTF8String:raw ?: "{}"]; free(raw);
    NSDictionary *st = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    if (![st isKindOfClass:[NSDictionary class]]) return @"";
    NSString *mode = [st[@"mode"] isKindOfClass:[NSString class]] ? st[@"mode"] : @"";
    NSString *endpoint = [st[@"endpoint"] isKindOfClass:[NSString class]] ? st[@"endpoint"] : @"";
    NSArray *peers = [st[@"peers"] isKindOfClass:[NSArray class]] ? st[@"peers"] : nil;
    NSMutableString *line = [NSMutableString string];
    if (mode.length || endpoint.length) [line appendFormat:@"连接信息：%@ %@", mode, endpoint];
    if (peers.count) [line appendFormat:@"；对端：%@", [peers componentsJoinedByString:@", "]];
    return line;
}

- (NSString *)newAIMarkdownName {
    NSDateFormatter *fmt = [[[NSDateFormatter alloc] init] autorelease];
    fmt.dateFormat = @"yyyyMMdd-HHmmss-SSS";
    return [NSString stringWithFormat:@"analysis-%@.md", [fmt stringFromDate:[NSDate date]]];
}

- (void)persistAIMarkdown {
    if (!_aiMarkdownName.length || !_aiDisplayMarkdown.length) return;
    char *r = GoSaveAnalysisMarkdown((char *)_aiMarkdownName.UTF8String, (char *)_aiDisplayMarkdown.UTF8String);
    NSString *res = [NSString stringWithUTF8String:r ?: ""]; free(r);
    if ([res hasPrefix:@"错误"]) [self appendText:[NSString stringWithFormat:@"[AI 存档失败：%@]\n", res]];
}

// 结果区在本地报告与 AI 对话之间切换，两边内容都保留。
- (void)showAnalysisText:(NSString *)text {
    _analysisResult.string = text;
    _analysisResult.enclosingScrollView.hidden = NO;
    _aiTranscript.enclosingScrollView.hidden = YES;
}

- (void)showAIChat {
    if (!_analysisVisible) [self openAnalysisCenter:nil];
    _aiTranscript.enclosingScrollView.hidden = NO;
    _analysisResult.enclosingScrollView.hidden = YES;
}

- (void)resetAIConversation:(NSString *)title {
    [_aiMessages release]; _aiMessages = [[NSMutableArray alloc] init];
    [_aiDisplayMarkdown release]; _aiDisplayMarkdown = [[NSMutableString alloc] initWithFormat:@"# %@\n", title];
    [_aiMarkdownName release]; _aiMarkdownName = [[self newAIMarkdownName] retain];
    [_aiTranscript.textStorage setAttributedString:mdPretty(_aiDisplayMarkdown)];
    _aiChatStatus.stringValue = @"新对话 · 数据只在点击发送后上传";
}

- (void)aiClearConversation:(id)sender {
    if (_aiBusy) return;
    [self resetAIConversation:@"AI 数据分析对话"];
    _aiQuestion.stringValue = @"";
    [self showAIChat];
    [_window makeFirstResponder:_aiQuestion];
}

- (void)aiFollowUp:(id)sender {
    [self showAIChat];
    [_window makeFirstResponder:_aiQuestion];
}

- (void)startAIRequest:(NSString *)prompt visibleQuestion:(NSString *)question {
    if (_aiBusy || !prompt.length) return;
    [self showAIChat];
    NSMutableArray *turns = [NSMutableArray arrayWithArray:_aiMessages];
    [turns addObject:@{@"role": @"user", @"content": prompt}];
    NSData *data = [NSJSONSerialization dataWithJSONObject:turns options:0 error:nil];
    NSString *json = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
    char *raw = GoAIStartStream((char *)json.UTF8String);
    NSData *response = [[NSString stringWithUTF8String:raw ?: "{}"] dataUsingEncoding:NSUTF8StringEncoding]; free(raw);
    NSDictionary *started = [NSJSONSerialization JSONObjectWithData:response options:0 error:nil];
    unsigned long long requestID = [started[@"id"] unsignedLongLongValue];
    if (!requestID) {
        _aiChatStatus.stringValue = started[@"error"] ?: @"AI 请求启动失败";
        return;
    }
    [_aiPendingPrompt release]; _aiPendingPrompt = [prompt copy];
    [_aiDisplayMarkdown appendFormat:@"\n---\n\n## %@\n\n%@\n\n## 回答\n\n", _aiMessages.count ? @"追问" : @"分析请求", question];
    _aiAnswerStart = _aiDisplayMarkdown.length;
    [_aiTranscript.textStorage setAttributedString:mdPretty(_aiDisplayMarkdown)];
    [_aiTranscript scrollRangeToVisible:NSMakeRange(_aiTranscript.string.length, 0)];
    _aiStreamID = requestID; _aiBusy = YES;
    _aiSendButton.title = @"停止"; _aiClearButton.enabled = NO; _aiQuestion.enabled = NO;
    _aiChatStatus.stringValue = @"AI 回答中…";
    _aiPollTimer = [NSTimer scheduledTimerWithTimeInterval:0.1 target:self selector:@selector(pollAIStream:) userInfo:nil repeats:YES];
}

- (void)aiSendMessage:(id)sender {
    if (_aiBusy) {
        GoAIStopStream(_aiStreamID);
        _aiChatStatus.stringValue = @"正在停止…";
        return;
    }
    NSString *question = [_aiQuestion.stringValue stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    if (!question.length) return;
    [self startAIRequest:question visibleQuestion:question];
    if (_aiBusy) _aiQuestion.stringValue = @"";
}

- (void)pollAIStream:(NSTimer *)timer {
    if (!_aiBusy || !_aiStreamID) return;
    char *raw = GoAIPollStream(_aiStreamID);
    NSData *data = [[NSString stringWithUTF8String:raw ?: "{}"] dataUsingEncoding:NSUTF8StringEncoding]; free(raw);
    NSDictionary *state = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    NSString *delta = state[@"delta"];
    if (delta.length) {
        [_aiDisplayMarkdown appendString:delta];
        // 流式片段用正文样式，未设颜色的文字在深色模式下会是黑字。
        NSDictionary *bodyStyle = @{NSFontAttributeName: [NSFont systemFontOfSize:12.5], NSForegroundColorAttributeName: NSColor.textColor};
        [_aiTranscript.textStorage appendAttributedString:[[[NSAttributedString alloc] initWithString:delta attributes:bodyStyle] autorelease]];
        [_aiTranscript scrollRangeToVisible:NSMakeRange(_aiTranscript.string.length, 0)];
    }
    if (![state[@"done"] boolValue]) return;
    [_aiPollTimer invalidate]; _aiPollTimer = nil;
    _aiBusy = NO; _aiStreamID = 0;
    _aiSendButton.title = @"发送"; _aiClearButton.enabled = YES; _aiQuestion.enabled = YES;
    NSString *answer = state[@"answer"] ?: @"";
    [_aiDisplayMarkdown replaceCharactersInRange:NSMakeRange(_aiAnswerStart, _aiDisplayMarkdown.length - _aiAnswerStart) withString:answer];
    NSString *error = state[@"error"] ?: @"";
    if ([state[@"stopped"] boolValue]) {
        [_aiDisplayMarkdown appendString:@"\n\n_已停止，保留已生成的部分。_"];
        _aiChatStatus.stringValue = @"已停止 · 部分回答已保留";
    } else if (error.length) {
        [_aiDisplayMarkdown appendFormat:@"\n\n**错误：** %@", error];
        _aiChatStatus.stringValue = error;
    } else {
        [_aiMessages addObject:@{@"role": @"user", @"content": _aiPendingPrompt ?: @""}];
        [_aiMessages addObject:@{@"role": @"assistant", @"content": answer}];
        _aiChatStatus.stringValue = @"回答完成 · 可以继续提问";
    }
    if (error.length && _aiMessages.count && !_aiQuestion.stringValue.length) _aiQuestion.stringValue = _aiPendingPrompt ?: @"";
    [_aiPendingPrompt release]; _aiPendingPrompt = nil;
    [_aiTranscript.textStorage setAttributedString:mdPretty(_aiDisplayMarkdown)];
    [_aiTranscript scrollRangeToVisible:NSMakeRange(_aiTranscript.string.length, 0)];
    [self persistAIMarkdown];
}

- (void)openAIArchiveFolder:(id)sender {
    char *dir = GoDatabaseInfo();
    NSString *arch = [[NSString stringWithUTF8String:dir ?: ""] stringByAppendingPathComponent:@"ai-analysis"]; free(dir);
    [[NSFileManager defaultManager] createDirectoryAtPath:arch withIntermediateDirectories:YES attributes:nil error:nil];
    [[NSWorkspace sharedWorkspace] openURL:[NSURL fileURLWithPath:arch isDirectory:YES]];
}

- (BOOL)checkAIReady {
    char *enabled = GoGetAISetting((char *)"deepseek.enabled");
    char *key = GoGetAISetting((char *)"deepseek.api_key");
    BOOL ready = strcmp(enabled ?: "", "true") == 0 && strlen(key ?: "") > 0;
    free(enabled); free(key);
    if (!ready) { [self showAIChat]; _aiChatStatus.stringValue = @"AI 未启用或 Key 未配置，请点“AI 设置”"; }
    return ready;
}

- (NSString *)preparedAIPromptKind:(NSString *)kind transport:(NSString *)transport content:(NSString *)content {
    char *raw = GoAIPreparePrompt((char *)kind.UTF8String, (char *)transport.UTF8String, (char *)content.UTF8String);
    NSData *data = [[NSString stringWithUTF8String:raw ?: "{}"] dataUsingEncoding:NSUTF8StringEncoding]; free(raw);
    NSDictionary *result = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    NSString *error = result[@"error"];
    if (error.length) { [self showAIChat]; _aiChatStatus.stringValue = error; return nil; }
    return result[@"prompt"];
}

- (void)beginAIAnalysisWithPrompt:(NSString *)prompt title:(NSString *)title summary:(NSString *)summary {
    [self showAIChat];
    if (_aiBusy) { _aiChatStatus.stringValue = @"请先停止当前回答，再开始新的分析"; return; }
    [self resetAIConversation:title];
    _aiQuestion.stringValue = @"";
    [self startAIRequest:prompt visibleQuestion:summary];
}

- (void)runAIPacketAnalysisWithInput:(NSString *)input title:(NSString *)title {
    if (_aiBusy) { [self showAIChat]; _aiChatStatus.stringValue = @"请先停止当前回答，再开始新的分析"; return; }
    if (![self checkAIReady]) return;
    NSString *prompt = [self preparedAIPromptKind:@"packet" transport:_mode.titleOfSelectedItem content:input];
    if (!prompt) return;
    NSString *summary = [NSString stringWithFormat:@"已发送 %@ 报文（%lu 字节）", _mode.titleOfSelectedItem, (unsigned long)[input lengthOfBytesUsingEncoding:NSUTF8StringEncoding]];
    [self beginAIAnalysisWithPrompt:prompt title:title summary:summary];
}

- (void)runAIAnalysis:(NSButton *)sender {
    if (_aiBusy) { [self showAIChat]; _aiChatStatus.stringValue = @"请先停止当前回答，再开始新的分析"; return; }

    // 当前展示的是数据库分析报告时，直接让 AI 深度分析这份数据库数据。
    if (_lastDatabaseReport.length > 0 && [_analysisResult.string isEqualToString:_lastDatabaseReport]) {
        if (![self checkAIReady]) return;
        NSString *report = _lastDatabaseReport;
        NSString *prompt = [self preparedAIPromptKind:@"report" transport:@"" content:report];
        if (!prompt) return;
        NSString *summary = [NSString stringWithFormat:@"已发送数据库报告（%lu 字节）", (unsigned long)[report lengthOfBytesUsingEncoding:NSUTF8StringEncoding]];
        [self beginAIAnalysisWithPrompt:prompt title:@"数据库 AI 深度分析" summary:summary];
        return;
    }

    NSArray *packets = [self analysisPackets];
    if (!packets.count) { [self showAnalysisText:@"没有可分析的数据。先点“开始本地分析”或“分析数据库…”，再点 AI 深度分析。"]; return; }
    NSMutableString *input = [NSMutableString string];
    NSString *conn = [self connectionInfoLine];
    if (conn.length) [input appendFormat:@"%@\n\n", conn];
    for (NSDictionary *p in packets) [input appendFormat:@"%@ %@\n", p[@"dir"] ?: @"", p[@"hex"] ?: @""];
    [self runAIPacketAnalysisWithInput:input title:@"AI 深度分析"];
}

- (void)toggleHexView:(id)sender {
    _hexView.state = _hexView.state == NSControlStateValueOn ? NSControlStateValueOff : NSControlStateValueOn;
    GoSetHexView(_hexView.state == NSControlStateValueOn);
}

- (NSString *)modeName { return _mode.titleOfSelectedItem; }
- (BOOL)isSerialMode { return [[self modeName] isEqualToString:@"串口"]; }
- (BOOL)isBridgeMode { return [[self modeName] isEqualToString:@"串口服务器"]; }
- (BOOL)isHTTPMode { return [[self modeName] isEqualToString:@"HTTP 客户端"]; }
- (BOOL)isNetworkMode { NSString *m = [self modeName]; return [m isEqualToString:@"TCP"] || [m isEqualToString:@"UDP"]; }
- (BOOL)isServerMode {
    if ([self isNetworkMode] || [self isBridgeMode]) return [_role.titleOfSelectedItem isEqualToString:@"服务端"];
    return NO;
}

- (void)setStatus:(NSString *)text color:(NSColor *)color {
    _status.stringValue = text;
    _status.textColor = color;
}

- (void)refresh:(id)sender {
    char *raw = GoListPorts();
    NSString *value = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    [_ports removeAllItems];
    if ([value hasPrefix:@"错误:"]) { [self alert:value]; return; }
    NSArray *items = value.length ? [value componentsSeparatedByString:@"\n"] : @[];
    [_ports addItemsWithObjectValues:items];
    // 把后台运行的虚拟串口设备也列出来,可直接在串口模式打开
    char *vraw = GoListVSerialLinks();
    NSString *vlinks = [NSString stringWithUTF8String:vraw ?: ""]; free(vraw);
    if (vlinks.length) [_ports addItemsWithObjectValues:[vlinks componentsSeparatedByString:@"\n"]];
    if (_ports.numberOfItems) [_ports selectItemAtIndex:0];
}

// 每秒刷新状态栏(连接状态 + RX/TX/运行时间/重连/错误)。
- (void)startStatsTimer {
    [NSTimer scheduledTimerWithTimeInterval:1.0 target:self selector:@selector(refreshStats:) userInfo:nil repeats:YES];
}

- (void)refreshStats:(NSTimer *)timer {
    char *raw = GoStats();
    NSString *text = [NSString stringWithUTF8String:raw ?: ""];
    free(raw);
    NSDictionary *stats = [NSJSONSerialization JSONObjectWithData:[text dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    if ([stats isKindOfClass:NSDictionary.class]) [self applyConnectionStats:stats];
    if (_connectionsWindow.isVisible) [self reloadConnections];
}

- (void)applyConnectionStats:(NSDictionary *)stats {
    NSInteger state = [stats[@"state"] integerValue];
    BOOL ready = state == 2, listening = [stats[@"listening"] boolValue];
    NSString *mode = stats[@"mode"] ?: @"";
    BOOL datagram = [stats[@"datagram"] boolValue] || [mode containsString:@"UDP"];
    NSString *title = @"● 未连接";
    NSColor *color = NSColor.secondaryLabelColor;
    if (ready) {
        title = listening ? @"● 监听中" : (datagram || [mode containsString:@"HTTP"] ? @"● 已就绪" : @"● 已连接");
        color = NSColor.systemGreenColor;
    } else if (state == 1 || state == 3) {
        title = state == 1 ? @"● 正在连接…" : @"● 正在重连…"; color = NSColor.systemOrangeColor;
    } else if (state == 5) { title = @"● 连接失败"; color = NSColor.systemRedColor; }
    else if (state == 4) { title = @"● 正在断开…"; }
    [self setStatus:title color:color];
    NSString *endpoint = stats[@"endpoint"] ?: @"";
    if (ready && ([mode containsString:@"串口"] || [mode isEqualToString:@"Serial"])) {
        endpoint = [NSString stringWithFormat:@"%@ %@", _ports.stringValue, endpoint];
        mode = [NSString stringWithFormat:@"%@ · %@ / %@ / %@ / %@", mode, _baud.stringValue, _data.stringValue, _parity.stringValue, _stop.stringValue];
    }
    _connectionDetail.stringValue = ready || state == 3 ? [NSString stringWithFormat:@"%@\n%@", mode, endpoint] : @"配置参数后建立连接\n统计为本次应用运行累计";
    _connectionDetail.toolTip = _connectionDetail.stringValue;
    NSString *elapsed = ready || state == 3 ? (stats[@"elapsed"] ?: @"—") : @"—";
    _connectionMetrics.stringValue = [NSString stringWithFormat:@"累计 RX  %@\n累计 TX  %@\n运行时间  %@\n重连  %@    错误  %@", stats[@"rx"] ?: @"0 条 · 0 B", stats[@"tx"] ?: @"0 条 · 0 B", elapsed, stats[@"reconnects"] ?: @0, stats[@"errors"] ?: @0];
    _connectionMetrics.toolTip = _connectionMetrics.stringValue;
    NSArray *peers = [stats[@"peers"] isKindOfClass:NSArray.class] ? stats[@"peers"] : @[];
    NSInteger count = [stats[@"peer_count"] integerValue];
    if (ready && count) {
        _peerInfo.stringValue = [NSString stringWithFormat:@"%ld 个 TCP 对端%@\n%@", (long)count, count > 3 ? @"（显示前 3 个）" : @"", [peers componentsJoinedByString:@"\n"]];
    } else {
        _peerInfo.stringValue = !ready ? @"尚未建立连接" : (listening ? @"等待客户端连接\n监听已启动，尚无客户端" : (datagram ? @"UDP 为无连接通信\n就绪不代表对端在线" : ([mode containsString:@"HTTP"] ? @"等待发送 HTTP 请求\n就绪不代表服务可达" : @"串口设备已打开")));
    }
    _peerInfo.toolTip = _peerInfo.stringValue;
}

- (void)refreshSendHistory {
    [_sendHistory removeAllItems];
    char *raw = GoRecentSends();
    NSString *v = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if (v.length) [_sendHistory addItemsWithTitles:[v componentsSeparatedByString:@"\n"]];
}

- (void)refreshFavorites {
    [_favorites removeAllItems];
    char *raw = GoFavoriteNames();
    NSString *v = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if (v.length) [_favorites addItemsWithTitles:[v componentsSeparatedByString:@"\n"]];
}

- (void)sendHistorySelected:(id)sender {
    NSString *txt = _sendHistory.titleOfSelectedItem;
    if (txt.length) _send.string = txt;
}

- (void)favoriteSelected:(id)sender {
    NSString *name = _favorites.titleOfSelectedItem;
    if (!name.length) return;
    char *raw = GoFavorite((char *)name.UTF8String);
    NSString *v = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if (v.length) _send.string = v;
}

- (void)saveFavorite:(id)sender {
    NSString *content = _send.string;
    if (!content.length) { [self alert:@"请先输入要收藏的报文"]; return; }
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = @"收藏当前报文";
    alert.informativeText = @"输入收藏名称:";
    [alert addButtonWithTitle:@"保存"];
    [alert addButtonWithTitle:@"取消"];
    NSTextField *field = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 260, 24)];
    alert.accessoryView = field;
    if ([alert runModal] != NSAlertFirstButtonReturn) return;
    NSString *name = [field.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
    if (!name.length) return;
    char *err = GoSaveFavorite((char *)name.UTF8String, (char *)content.UTF8String);
    NSString *msg = [NSString stringWithUTF8String:err ?: ""]; free(err);
    if (msg.length) { [self alert:msg]; return; }
    [self refreshFavorites];
    [self appendText:[NSString stringWithFormat:@"[已收藏报文:%@]\n", name]];
}

- (void)deleteFavorite:(id)sender {
    NSString *name = _favorites.titleOfSelectedItem;
    if (!name.length) { [self alert:@"请先选择要删除的收藏"]; return; }
    GoDeleteFavorite((char *)name.UTF8String);
    [self refreshFavorites];
    [self appendText:[NSString stringWithFormat:@"[已删除收藏:%@]\n", name]];
}

- (void)openToolbox:(id)sender {
    if (!_toolboxWindow) {
        _toolboxWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 560, 380)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable
            backing:NSBackingStoreBuffered defer:NO];
        _toolboxWindow.title = @"工具箱";
        _toolboxWindow.releasedWhenClosed = NO;
        NSView *v = _toolboxWindow.contentView;

        [v addSubview:Label(@"输入(HEX 如 01 03 00 0A；文本、十进制、Base64、Unix 时间戳直接输入)", NSMakeRect(16, 348, 528, 20))];
        _toolboxInput = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 316, 528, 26)];
        [v addSubview:_toolboxInput];

        NSArray *titles = @[@"CRC16 Modbus", @"CRC16", @"CRC32", @"XOR", @"SUM"];
        for (NSUInteger i = 0; i < titles.count; i++) {
            NSButton *b = [NSButton buttonWithTitle:titles[i] target:self action:@selector(calcChecksum:)];
            b.frame = NSMakeRect(16 + i * 108, 278, 104, 28);
            b.tag = (NSInteger)i;
            [v addSubview:b];
        }
        // 两行通用转换:按钮上挂 kind,统一走 calcToolbox:。
        NSArray *rows = @[
            @[@[@"Base64 编码", @"base64enc"], @[@"Base64 解码", @"base64dec"], @[@"Unix 时间戳", @"unixtime"]],
            @[@[@"HEX → 文本", @"hex2text"], @[@"文本 → HEX", @"text2hex"], @[@"HEX → 十进制", @"hex2dec"], @[@"十进制 → HEX", @"dec2hex"]],
        ];
        for (NSUInteger r = 0; r < rows.count; r++) {
            NSArray *row = rows[r];
            for (NSUInteger i = 0; i < row.count; i++) {
                NSButton *b = [NSButton buttonWithTitle:row[i][0] target:self action:@selector(calcToolbox:)];
                b.frame = NSMakeRect(16 + i * 132, 240 - r * 38, 128, 28);
                [v addSubview:b];
                objc_setAssociatedObject(b, "kind", row[i][1], OBJC_ASSOCIATION_RETAIN_NONATOMIC);
            }
        }
        // 结果可能多行(十进制/HEX 转换),用可换行、可选中的只读文本,方便复制。
        _toolboxOutput = [NSTextField wrappingLabelWithString:@""];
        _toolboxOutput.frame = NSMakeRect(16, 52, 528, 138);
        _toolboxOutput.selectable = YES;
        _toolboxOutput.font = [NSFont monospacedSystemFontOfSize:12 weight:NSFontWeightRegular];
        [_toolboxOutput retain];
        [v addSubview:_toolboxOutput];
        NSButton *copy = [NSButton buttonWithTitle:@"复制结果" target:self action:@selector(copyToolboxResult:)];
        copy.frame = NSMakeRect(16, 14, 100, 28);
        [v addSubview:copy];
        [_toolboxWindow center];
    }
    [_toolboxWindow makeKeyAndOrderFront:nil];
}

- (void)calcChecksum:(NSButton *)sender {
    NSArray *kinds = @[@"modbus", @"crc16", @"crc32", @"xor", @"sum"];
    NSString *kind = kinds[sender.tag];
    char *raw = GoChecksum((char *)kind.UTF8String, (char *)_toolboxInput.stringValue.UTF8String);
    NSString *result = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    _toolboxOutput.stringValue = result;
}

- (void)copyToolboxResult:(id)sender {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    [pb setString:(_toolboxOutput.stringValue ?: @"") forType:NSPasteboardTypeString];
}

- (void)calcToolbox:(NSButton *)sender {
    NSString *kind = objc_getAssociatedObject(sender, "kind");
    char *raw = GoChecksum((char *)kind.UTF8String, (char *)_toolboxInput.stringValue.UTF8String);
    NSString *result = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    _toolboxOutput.stringValue = result;
}

- (void)openConnectionsManager:(id)sender {
    if (!_connectionsWindow) {
        _connectionsWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 600, 400)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable
            backing:NSBackingStoreBuffered defer:NO];
        _connectionsWindow.title = @"连接管理";
        _connectionsWindow.releasedWhenClosed = NO;
        _connectionsWindow.delegate = self;
        NSView *v = _connectionsWindow.contentView;
        _connectionsList = [[NSMutableArray alloc] init];

        NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(16, 190, 568, 194)] autorelease];
        scroll.borderType = NSBezelBorder; scroll.hasVerticalScroller = YES;
        scroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        _connectionsTable = [[NSTableView alloc] initWithFrame:scroll.contentView.bounds];
        _connectionsTable.font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightRegular];
        _connectionsTable.usesAlternatingRowBackgroundColors = YES;
        _connectionsTable.dataSource = self;
        NSArray *ids = @[@"id", @"transport", @"remote", @"rx", @"tx"];
        NSArray *titles = @[@"连接 ID", @"类型", @"远端", @"RX", @"TX"];
        NSArray *widths = @[@148, @52, @150, @78, @78];
        for (NSUInteger i = 0; i < ids.count; i++) {
            NSTableColumn *c = [[[NSTableColumn alloc] initWithIdentifier:ids[i]] autorelease];
            c.title = titles[i]; c.width = [widths[i] doubleValue];
            [_connectionsTable addTableColumn:c];
        }
        scroll.documentView = _connectionsTable;
        NSMenu *menu = [[[NSMenu alloc] initWithTitle:@""] autorelease];
        [menu addItemWithTitle:@"向此连接发送" action:@selector(sendToClickedConnection:) keyEquivalent:@""];
        [menu addItemWithTitle:@"断开此连接" action:@selector(disconnectClickedConnection:) keyEquivalent:@""];
        [menu addItemWithTitle:@"复制连接 ID" action:@selector(copyClickedConnectionID:) keyEquivalent:@""];
        _connectionsTable.menu = menu;
        [v addSubview:scroll];

        [v addSubview:Label(@"向选中连接发送（TCP 服务端可点单个客户端；UDP 为选中对端）", NSMakeRect(16, 164, 560, 18))];
        _connTargetInput = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 134, 350, 26)];
        _connTargetInput.placeholderString = @"输入要发送的数据"; _connTargetInput.delegate = self;
        _connTargetInput.autoresizingMask = NSViewWidthSizable; [v addSubview:_connTargetInput];
        _connHexCheck = [[NSButton checkboxWithTitle:@"HEX" target:self action:@selector(validateTargetSendAction:)] retain];
        _connHexCheck.state = NSControlStateValueOn;
        _connHexCheck.frame = NSMakeRect(374, 134, 58, 26); _connHexCheck.autoresizingMask = NSViewMinXMargin; [v addSubview:_connHexCheck];
        _connEol = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(436, 132, 78, 28) pullsDown:NO];
        [_connEol addItemsWithTitles:@[@"无", @"LF", @"CR", @"CRLF"]];
        _connEol.target = self; _connEol.action = @selector(validateTargetSendAction:);
        _connEol.autoresizingMask = NSViewMinXMargin; [v addSubview:_connEol];
        NSButton *sendBtn = [NSButton buttonWithTitle:@"发送" target:self action:@selector(sendToSelectedConnection:)];
        sendBtn.frame = NSMakeRect(518, 132, 66, 30); sendBtn.autoresizingMask = NSViewMinXMargin; [v addSubview:sendBtn];

        _connValidateLabel = [[NSTextField alloc] initWithFrame:NSMakeRect(16, 106, 568, 18)];
        _connValidateLabel.editable = NO; _connValidateLabel.bordered = NO; _connValidateLabel.drawsBackground = NO;
        _connValidateLabel.textColor = NSColor.secondaryLabelColor;
        _connValidateLabel.font = [NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular];
        _connValidateLabel.autoresizingMask = NSViewWidthSizable; [v addSubview:_connValidateLabel];

        NSBox *sep = [[[NSBox alloc] initWithFrame:NSMakeRect(16, 92, 568, 1)] autorelease];
        sep.boxType = NSBoxSeparator; sep.autoresizingMask = NSViewWidthSizable; [v addSubview:sep];

        [v addSubview:Label(@"最大连接数(0=不限)", NSMakeRect(16, 56, 130, 22))];
        _maxConnField = [[NSTextField alloc] initWithFrame:NSMakeRect(150, 54, 60, 26)];
        _maxConnField.stringValue = @"0"; _maxConnField.alignment = NSTextAlignmentRight; [v addSubview:_maxConnField];
        _replyLatestCheck = [[NSButton checkboxWithTitle:@"串口回复最新请求的连接（服务器模式）" target:nil action:nil] retain];
        _replyLatestCheck.frame = NSMakeRect(224, 54, 268, 26); [v addSubview:_replyLatestCheck];
        NSButton *applyBtn = [NSButton buttonWithTitle:@"应用策略" target:self action:@selector(applyConnectionPolicy:)];
        applyBtn.frame = NSMakeRect(500, 52, 84, 30); applyBtn.autoresizingMask = NSViewMinXMargin; [v addSubview:applyBtn];

        [v addSubview:Label(@"提示：接收与入库始终由引擎完成；此窗口每秒自动刷新。", NSMakeRect(16, 20, 568, 18))];
        [_connectionsWindow center];
    }
    [self reloadConnections];
    [self validateTargetSend];
    [_connectionsWindow makeKeyAndOrderFront:nil];
}

- (NSInteger)clickedConnectionRow {
    NSInteger row = _connectionsTable.clickedRow;
    return row >= 0 ? row : _connectionsTable.selectedRow;
}

- (void)reloadConnections {
    if (!_connectionsTable) return;
    char *raw = GoConnections();
    NSString *text = [NSString stringWithUTF8String:raw ?: "[]"]; free(raw);
    NSArray *arr = [NSJSONSerialization JSONObjectWithData:[text dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    NSInteger selected = _connectionsTable.selectedRow;
    NSString *selectedID = (selected >= 0 && selected < (NSInteger)_connectionsList.count) ? _connectionsList[selected][@"id"] : nil;
    [_connectionsList removeAllObjects];
    if ([arr isKindOfClass:NSArray.class]) {
        for (NSDictionary *c in arr) {
            if (![c isKindOfClass:NSDictionary.class]) continue;
            [_connectionsList addObject:@{
                @"id": c[@"id"] ?: @"",
                @"transport": c[@"transport"] ?: @"",
                @"remote": c[@"remote_address"] ?: @"",
                @"rx": [NSString stringWithFormat:@"%@ · %@ B", c[@"rx_count"] ?: @0, c[@"rx_bytes"] ?: @0],
                @"tx": [NSString stringWithFormat:@"%@ · %@ B", c[@"tx_count"] ?: @0, c[@"tx_bytes"] ?: @0],
            }];
        }
    }
    [_connectionsTable reloadData];
    if (selectedID.length) {
        [_connectionsList enumerateObjectsUsingBlock:^(NSDictionary *c, NSUInteger idx, BOOL *stop) {
            if ([c[@"id"] isEqualToString:selectedID]) {
                [_connectionsTable selectRowIndexes:[NSIndexSet indexSetWithIndex:idx] byExtendingSelection:NO];
                *stop = YES;
            }
        }];
    }
}

- (void)sendConnectionRow:(NSInteger)row {
    if (row < 0 || row >= (NSInteger)_connectionsList.count) { [self alert:@"请先选择一个连接"]; return; }
    NSString *input = _connTargetInput.stringValue;
    if (!input.length) { [self alert:@"请输入要发送的数据"]; return; }
    NSDictionary *c = _connectionsList[row];
    BOOL udp = [c[@"transport"] isEqualToString:@"UDP"];
    NSString *cid = udp ? @"" : c[@"id"];
    NSString *addr = udp ? c[@"remote"] : @"";
    int hex = _connHexCheck.state == NSControlStateValueOn ? 1 : 0;
    NSString *eol = _connEol.titleOfSelectedItem ?: @"无";
    char *raw = GoSendTarget((char *)cid.UTF8String, (char *)addr.UTF8String, (char *)input.UTF8String, hex, (char *)eol.UTF8String);
    NSString *err = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if (err.length) { [self alert:err]; return; }
    [self reloadConnections];
}
- (void)sendToSelectedConnection:(id)sender { [self sendConnectionRow:_connectionsTable.selectedRow]; }
- (void)sendToClickedConnection:(id)sender { [self sendConnectionRow:[self clickedConnectionRow]]; }

- (void)disconnectClickedConnection:(id)sender {
    NSInteger row = [self clickedConnectionRow];
    if (row < 0 || row >= (NSInteger)_connectionsList.count) return;
    NSDictionary *c = _connectionsList[row];
    if ([c[@"transport"] isEqualToString:@"UDP"]) { [self alert:@"UDP 为无连接通信，无连接可断开"]; return; }
    char *raw = GoDisconnectTarget((char *)[c[@"id"] UTF8String]);
    NSString *err = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if (err.length) { [self alert:err]; return; }
    [self reloadConnections];
}

- (void)copyClickedConnectionID:(id)sender {
    NSInteger row = [self clickedConnectionRow];
    if (row < 0 || row >= (NSInteger)_connectionsList.count) return;
    [[NSPasteboard generalPasteboard] clearContents];
    [[NSPasteboard generalPasteboard] setString:_connectionsList[row][@"id"] forType:NSPasteboardTypeString];
}

- (void)applyConnectionPolicy:(id)sender {
    int maximum = _maxConnField.intValue;
    if (maximum < 0) { maximum = 0; _maxConnField.stringValue = @"0"; }
    int latest = _replyLatestCheck.state == NSControlStateValueOn ? 1 : 0;
    GoConnectionPolicy(maximum, latest);
    _connValidateLabel.textColor = NSColor.secondaryLabelColor;
    _connValidateLabel.stringValue = [NSString stringWithFormat:@"已应用：最大连接数 %d，串口回复%@", maximum, latest ? @"最新请求连接" : @"全部连接（广播）"];
}

- (void)validateTargetSendAction:(id)sender { [self validateTargetSend]; }
- (void)validateTargetSend {
    if (!_connTargetInput) return;
    int hex = _connHexCheck.state == NSControlStateValueOn ? 1 : 0;
    NSString *eol = _connEol.titleOfSelectedItem ?: @"无";
    char *raw = GoValidateSend((char *)_connTargetInput.stringValue.UTF8String, hex, (char *)eol.UTF8String);
    NSString *text = [NSString stringWithUTF8String:raw ?: "{}"]; free(raw);
    NSDictionary *val = [NSJSONSerialization JSONObjectWithData:[text dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    if (![val isKindOfClass:NSDictionary.class]) return;
    NSString *err = val[@"error"];
    if ([err isKindOfClass:NSString.class] && err.length) {
        _connValidateLabel.textColor = NSColor.systemRedColor;
        _connValidateLabel.stringValue = [@"✗ " stringByAppendingString:err];
    } else {
        _connValidateLabel.textColor = NSColor.secondaryLabelColor;
        _connValidateLabel.stringValue = [NSString stringWithFormat:@"✓ %@ 字节   %@", val[@"bytes"] ?: @0, val[@"hex"] ?: @""];
    }
}

- (void)resetToDisconnected {
    [self stopTimer];
    if ([_loopButton.title isEqualToString:@"停止循环"]) {
        char *raw = GoToggleLoop((char *)"", 0, (char *)"无", 0, 10);
        free(raw);
        [self loopDone];
    }
    _connected = NO;
    _mode.enabled = YES;
    [self setStatus:@"● 未连接" color:NSColor.secondaryLabelColor];
    [self modeChanged:nil];
    [self refreshStats:nil];
}

// 新建实例:用 open -n 强制再启动一个进程(多开)。
- (void)newInstance:(id)sender {
    NSString *path = [[NSBundle mainBundle] bundlePath];
    NSTask *task = [[NSTask alloc] init];
    task.launchPath = @"/usr/bin/open";
    task.arguments = @[@"-n", path];
    [task launch];
}

// 连接被动断开(远端关闭、串口拔出等),由 Go 引擎的 onClosed 回调触发。
- (void)connectionClosed:(unsigned long long)epoch {
    if (!GoIsCurrentDisconnectedEpoch(epoch)) return;
    // 后台连接成功的回调还没回到主线程时,被动断开的通知可能先到:记下原会话代数。
    // 若用户已发起新连接,旧代数会失效,不能误断新连接。
    if (_connecting) {
        _closedWhileConnecting = YES;
        _closedWhileConnectingEpoch = epoch;
        return;
    }
    if (!_connected) return;
    GoDisconnect();
    [self resetToDisconnected];
}

- (void)toggleConnect:(id)sender {
    if (_connecting) return;
    if (_connected) {
        GoDisconnect();
        [self resetToDisconnected];
        [self appendText:@"\n[已停止]\n"];
        return;
    }

    NSString *mode = [self modeName];
    BOOL serial = [self isSerialMode], bridge = [self isBridgeMode];
    BOOL http = [self isHTTPMode], net = [self isNetworkMode], server = [self isServerMode];
    NSString *serialName = _ports.stringValue;
    if ((serial || bridge) && !serialName.length) { [self alert:@"请选择串口"]; return; }

    NSString *endpoint;
    if (http) {
        endpoint = [_ip.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
        if (!endpoint.length) { [self alert:@"请输入 URL"]; return; }
    } else if (net || bridge) {
        NSString *ip = [_ip.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
        NSString *port = [_port.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
        if (port.integerValue <= 0) { [self alert:@"请输入有效端口"]; return; }
        if (!server && !ip.length) { [self alert:@"客户端请输入服务器 IP"]; return; }
        endpoint = [NSString stringWithFormat:@"%@:%@", ip, port]; // 服务端 IP 可空 → ":端口"
    } else {
        endpoint = serialName;
    }

    BOOL hex = _hexView.state == NSControlStateValueOn;
    // 参数在主线程取好;连接放到后台:TCP 拨号到不通的地址要等到超时,
    // 同步调用会让整个窗口卡住转彩球。连接期间禁用按钮与模式切换,防止重复点击。
    int baud = _baud.intValue, dataBits = _data.intValue, stopBits = _stop.intValue;
    NSString *parity = _parity.stringValue ?: @"";
    NSString *protocol = _bridgeProtocol.titleOfSelectedItem ?: @"";
    NSString *role = _role.titleOfSelectedItem ?: @"";
    _connecting = YES;
    _closedWhileConnecting = NO;
    _closedWhileConnectingEpoch = 0;
    _connect.enabled = NO; _connect.title = @"连接中…"; _mode.enabled = NO;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        char *err;
        if (bridge) err = GoStartSerialServer((char *)serialName.UTF8String, baud, dataBits, stopBits,
                                               (char *)parity.UTF8String, (char *)protocol.UTF8String,
                                               (char *)role.UTF8String, (char *)endpoint.UTF8String, hex);
        else if ([mode isEqualToString:@"TCP"]) err = server ? GoListen((char *)endpoint.UTF8String, hex)
                                                             : GoConnectTCP((char *)endpoint.UTF8String, hex);
        else if ([mode isEqualToString:@"UDP"]) err = server ? GoListenUDP((char *)endpoint.UTF8String, hex)
                                                             : GoConnectUDP((char *)endpoint.UTF8String, hex);
        else if (http) err = GoConnectHTTP((char *)endpoint.UTF8String);
        else err = GoConnect((char *)endpoint.UTF8String, baud, dataBits, stopBits, (char *)parity.UTF8String, hex);
        NSString *message = [NSString stringWithUTF8String:err ?: ""]; free(err);
        dispatch_async(dispatch_get_main_queue(), ^{
            _connecting = NO;
            _connect.enabled = YES;
            if (message.length) {
                _closedWhileConnecting = NO;
                _closedWhileConnectingEpoch = 0;
                _mode.enabled = YES;
                [self modeChanged:nil]; // 恢复按钮标题与控件状态
                [self refreshStats:nil];
                [self alert:message];
                return;
            }
            _connected = YES; _mode.enabled = NO;
            _ports.enabled = NO; _refresh.enabled = NO; _ip.enabled = NO; _port.enabled = NO;
            _role.enabled = NO; _bridgeProtocol.enabled = NO;
            for (NSControl *control in _serialControls) control.enabled = NO;
            _connect.title = server ? @"停止监听" : @"断开";
            NSString *modeDesc = net ? [NSString stringWithFormat:@"%@ %@", mode, role] : mode;
            [self refreshStats:nil];
            if (bridge)
                [self appendText:[NSString stringWithFormat:@"[串口服务器已启动：%@ ↔ %@ %@ %@]\n", serialName,
                                  protocol, role, endpoint]];
            else
                [self appendText:[NSString stringWithFormat:@"[%@ %@ %@]\n", server ? @"正在监听" : @"已连接", modeDesc, endpoint]];
            [self reloadHistory];
            if (_closedWhileConnecting) {
                unsigned long long closedEpoch = _closedWhileConnectingEpoch;
                _closedWhileConnecting = NO;
                _closedWhileConnectingEpoch = 0;
                [self connectionClosed:closedEpoch];
            }
        });
    });
}

// sendInBackground: 读当前发送框内容,在后台发送,完成后在主线程回调 done
// (message 为空表示成功)。HTTP 模式要等响应(客户端超时 10 秒),TCP 对端
// 不收时写入最多阻塞 5 秒,放主线程会卡住窗口。
- (void)sendInBackground:(void (^)(NSString *message))done {
    BOOL http = [self isHTTPMode], hex = _hexSend.state == NSControlStateValueOn;
    NSString *text = [[_send.string copy] autorelease];
    NSString *eol = _eol.stringValue ?: @"";
    void (^finish)(NSString *) = [[done copy] autorelease];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        char *err = http ? GoHTTPRequest((char *)text.UTF8String)
                         : GoSend((char *)text.UTF8String, hex, (char *)eol.UTF8String);
        NSString *message = [NSString stringWithUTF8String:err ?: ""]; free(err);
        dispatch_async(dispatch_get_main_queue(), ^{ finish(message); });
    });
}

- (void)send:(id)sender {
    if (_sending) return;
    _sending = YES;
    [self sendInBackground:^(NSString *message) {
        _sending = NO;
        if (message.length) [self alert:message];
    }];
}

// timerFired: 定时发送也在后台发。上一次还没发完就跳过这一拍,不堆积;
// 发送失败时若定时器已被停掉或重开(代数变了),这是停止/断开带来的预期失败,
// 不弹窗,也不能去停掉新开的定时器。
- (void)timerFired:(NSTimer *)timer {
    if (_timerSending) return;
    _timerSending = YES;
    NSUInteger gen = _timerGen;
    [self sendInBackground:^(NSString *message) {
        _timerSending = NO;
        if (!message.length || gen != _timerGen || !_sendTimer) return;
        [self stopTimer];
        [self alert:[@"定时发送已停止：" stringByAppendingString:message]];
    }];
}

- (void)toggleTimer:(id)sender {
    if (_sendTimer) { [self stopTimer]; return; }
    if (!_connected) { [self alert:@"请先连接或开始监听"]; return; }
    if ([_loopButton.title isEqualToString:@"停止循环"]) { [self alert:@"请先停止循环发送"]; return; }
    if (!_send.string.length && (_hexSend.state == NSControlStateValueOn || [_eol.stringValue isEqualToString:@"无"])) {
        [self alert:@"请输入要发送的数据"]; return;
    }
    NSInteger milliseconds = _interval.integerValue;
    if (milliseconds < 10) { [self alert:@"定时间隔不能小于 10 ms"]; return; }
    _timerGen++;
    _sendTimer = [NSTimer scheduledTimerWithTimeInterval:milliseconds / 1000.0 target:self
        selector:@selector(timerFired:) userInfo:nil repeats:YES];
    _interval.enabled = NO; _loopCount.enabled = NO; _loopSend.enabled = NO;
    _timerButton.title = @"停止定时"; _quickTimerButton.title = @"停止定时"; _loopButton.enabled = NO;
    [self appendText:[NSString stringWithFormat:@"\n[已开始定时发送：%ld ms]\n", (long)milliseconds]];
}

- (void)stopTimer {
    if (!_sendTimer) return;
    [_sendTimer invalidate]; _sendTimer = nil;
    _timerGen++;
    _interval.enabled = YES; _loopCount.enabled = YES; _loopSend.enabled = YES;
    _timerButton.title = @"开始定时"; _quickTimerButton.title = @"开始定时"; _loopButton.enabled = YES;
    [self appendText:@"\n[已停止定时发送]\n"];
}

- (void)toggleLoop:(id)sender {
    if ([_loopButton.title isEqualToString:@"循环发送"] && _sendTimer) {
        [self alert:@"请先停止定时发送"]; return;
    }
    BOOL loopEnabled = _loopSend.state == NSControlStateValueOn;
    NSString *input = _send.string;
    if ([_loopButton.title isEqualToString:@"循环发送"] && !_connected) { [self alert:@"请先连接或开始监听"]; return; }
    if ([_loopButton.title isEqualToString:@"循环发送"] && !input.length) { [self alert:@"请输入要发送的数据"]; return; }
    BOOL hex = _hexSend.state == NSControlStateValueOn;
    NSString *eol = _eol.stringValue;
    int count = loopEnabled ? (int)_loopCount.integerValue : 1;
    int ms = (int)_interval.integerValue;
    if ([_loopButton.title isEqualToString:@"循环发送"] && ms < 10) { [self alert:@"发送间隔不能小于 10 ms"]; return; }
    char *raw = GoToggleLoop((char *)input.UTF8String, hex ? 1 : 0, (char *)eol.UTF8String, count, ms);
    NSString *result = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if ([result isEqualToString:@"started"]) {
        _loopButton.title = @"停止循环";
        _interval.enabled = NO; _loopCount.enabled = NO; _loopSend.enabled = NO; _timerButton.enabled = NO; _quickTimerButton.enabled = NO;
    } else if ([result isEqualToString:@"stopped"]) {
        _loopButton.title = @"循环发送";
        _interval.enabled = YES; _loopCount.enabled = YES; _loopSend.enabled = YES; _timerButton.enabled = YES; _quickTimerButton.enabled = YES;
    } else if ([result hasPrefix:@"error:"]) {
        [self alert:[result substringFromIndex:6]];
    }
}

- (void)loopDone {
    _loopButton.title = @"循环发送";
    _interval.enabled = YES; _loopCount.enabled = YES; _loopSend.enabled = YES; _timerButton.enabled = YES; _quickTimerButton.enabled = YES;
}

- (void)hexViewChanged:(id)sender {
    NSTableColumn *col = [_dataTable tableColumnWithIdentifier:@"ascii"];
    if (col) col.hidden = (_hexView.state != NSControlStateValueOn);
}
- (void)roleChanged:(id)sender { [self modeChanged:sender]; }
- (void)modeChanged:(id)sender {
    BOOL serial = [self isSerialMode], bridge = [self isBridgeMode];
    BOOL http = [self isHTTPMode], net = [self isNetworkMode];
    BOOL usesSerialName = serial || bridge;
    BOOL usesNet = net || bridge;              // 需要角色 + IP + 端口
    BOOL server = [self isServerMode];

    // 串口名 / URL 标签行
    _endpointLabel.hidden = !usesSerialName;
    _endpointLabel.stringValue = @"串口设备";
    _ports.hidden = !usesSerialName; _refresh.hidden = !usesSerialName;
    for (NSView *c in _serialControls) c.hidden = !usesSerialName;
    _protocolLabel.hidden = !bridge; _bridgeProtocol.hidden = !bridge;
    _roleLabel.hidden = !usesNet; _role.hidden = !usesNet;
    _ipLabel.hidden = !(usesNet || http); _ip.hidden = !(usesNet || http);
    _ipLabel.stringValue = http ? @"请求 URL" : (net ? (server ? @"监听地址" : @"服务器 IP") : @"IP 地址");
    _portLabel.hidden = !usesNet; _port.hidden = !usesNet;

    _endpointForm.hidden = !usesSerialName;
    _serialForm.hidden = !usesSerialName;
    _networkForm.hidden = !usesNet;
    _protocolField.hidden = !bridge;
    _addressForm.hidden = !(usesNet || http);
    _portField.hidden = !usesNet;

    _connect.title = bridge ? (server ? @"启动服务器" : @"连接并启动") : (server ? @"开始监听" : @"连接");

    if (usesNet) [self populateIPs:server]; else [_ip removeAllItems]; // 列出本机 IP 供选择
    if (sender) { // 切换模式/角色时填默认值
        if (http) {
            _ip.stringValue = @"http://39.107.191.77:8080/api/data";
        } else if (usesNet) {
            _ip.stringValue = server ? @"0.0.0.0" : [self localIP];
            if (!_port.stringValue.length) _port.stringValue = @"9000";
        }
    }
    if (usesSerialName) [self refresh:nil];

    BOOL en = !_connected;
    _ports.enabled = en; _refresh.enabled = en; _ip.enabled = en; _port.enabled = en;
    _role.enabled = en; _bridgeProtocol.enabled = en;
    for (NSControl *c in _serialControls) c.enabled = en;
    [self layoutConnectionPane];
}

- (NSString *)localIP {
    char *raw = GoLocalIP();
    NSString *ip = [NSString stringWithUTF8String:raw ?: "127.0.0.1"]; free(raw);
    return ip.length ? ip : @"127.0.0.1";
}

- (void)populateIPs:(BOOL)server {
    char *raw = GoLocalIPs();
    NSString *v = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    NSString *current = _ip.stringValue;
    [_ip removeAllItems];
    if (server) [_ip addItemWithObjectValue:@"0.0.0.0"]; // 服务端:监听所有网卡
    if (v.length) [_ip addItemsWithObjectValues:[v componentsSeparatedByString:@"\n"]];
    _ip.stringValue = current; // 保留用户已输入内容
}

- (NSString *)nowTime {
    NSDateFormatter *fmt = [[[NSDateFormatter alloc] init] autorelease];
    fmt.dateFormat = @"HH:mm:ss";
    return [fmt stringFromDate:[NSDate date]];
}

- (NSDictionary *)parseParameters:(NSString *)params {
    NSMutableDictionary *dict = [NSMutableDictionary dictionary];
    for (NSString *pair in [params componentsSeparatedByString:@","]) {
        NSRange eq = [pair rangeOfString:@"="];
        if (eq.location != NSNotFound)
            dict[[pair substringToIndex:eq.location]] = [pair substringFromIndex:eq.location + 1];
    }
    return dict;
}

- (void)reloadHistory {
    char *raw = GoRecentSessions();
    NSString *value = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    while (_history.numberOfItems > 1) [_history removeItemAtIndex:1];
    for (NSString *line in [value componentsSeparatedByString:@"\n"]) {
        if (!line.length) continue;
        NSArray *f = [line componentsSeparatedByString:@"\x1f"];
        if (f.count < 3) continue;
        NSString *mode = f[0], *endpoint = f[1], *parameters = f[2];
        NSString *where = endpoint.length ? endpoint : ([self parseParameters:parameters][@"serial"] ?: @"");
        NSString *when = (f.count > 3 && [f[3] length] >= 16)
            ? [[f[3] substringWithRange:NSMakeRange(5, 11)] stringByReplacingOccurrencesOfString:@"T" withString:@" "] : @"";
        [_history addItemWithTitle:[NSString stringWithFormat:@"%@ · %@  (%@)", mode, where, when]];
        _history.lastItem.representedObject = @{@"mode": mode, @"endpoint": endpoint, @"parameters": parameters};
    }
}

- (void)fillIPPort:(NSString *)endpoint {
    NSRange colon = [endpoint rangeOfString:@":" options:NSBackwardsSearch];
    if (colon.location != NSNotFound) {
        _ip.stringValue = [endpoint substringToIndex:colon.location];
        _port.stringValue = [endpoint substringFromIndex:colon.location + 1];
    } else {
        _ip.stringValue = endpoint;
    }
}

- (void)historySelected:(id)sender {
    NSDictionary *info = _history.selectedItem.representedObject;
    if (!info) return;
    if (_connected) { [self alert:@"请先断开当前连接再切换历史配置"]; return; }
    NSString *storedMode = info[@"mode"], *endpoint = info[@"endpoint"];
    NSDictionary *p = [self parseParameters:info[@"parameters"]];

    // 存储的是细分模式(如 TCP 客户端),映射到 UI 的"模式 + 角色"
    NSString *uiMode = storedMode, *role = nil;
    if ([storedMode hasPrefix:@"TCP"]) { uiMode = @"TCP"; role = [storedMode hasSuffix:@"服务端"] ? @"服务端" : @"客户端"; }
    else if ([storedMode hasPrefix:@"UDP"]) { uiMode = @"UDP"; role = [storedMode hasSuffix:@"服务端"] ? @"服务端" : @"客户端"; }
    else if ([storedMode isEqualToString:@"串口服务器"]) { role = [p[@"role"] length] ? p[@"role"] : @"服务端"; }

    [_mode selectItemWithTitle:uiMode];
    if (role) [_role selectItemWithTitle:role];
    [self modeChanged:nil];

    if ([self isBridgeMode]) {
        if ([p[@"serial"] length]) _ports.stringValue = p[@"serial"];
        if ([p[@"protocol"] length]) [_bridgeProtocol selectItemWithTitle:p[@"protocol"]];
        [self fillIPPort:endpoint];
    } else if ([self isNetworkMode]) {
        [self fillIPPort:endpoint];
    } else if ([self isHTTPMode]) {
        _ip.stringValue = endpoint;
    } else {
        _ports.stringValue = endpoint;
    }
    if ([p[@"baud"] length]) _baud.stringValue = p[@"baud"];
    if ([p[@"data"] length]) _data.stringValue = p[@"data"];
    if ([p[@"parity"] length]) _parity.stringValue = p[@"parity"];
    if ([p[@"stop"] length]) _stop.stringValue = p[@"stop"];
    [self appendText:[NSString stringWithFormat:@"[已载入历史连接：%@ · %@]\n", storedMode, endpoint.length ? endpoint : (p[@"serial"] ?: @"")]];
}

- (void)openVSerialManager:(id)sender {
    if (!_vsWindow) {
        _vsList = [[NSMutableArray alloc] init];
        _vsWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 620, 420)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
            backing:NSBackingStoreBuffered defer:NO];
        _vsWindow.title = @"虚拟串口映射(后台运行,可多个)";
        _vsWindow.releasedWhenClosed = NO;
        NSView *v = _vsWindow.contentView;

        [v addSubview:Label(@"TCP 端点 → 本机虚拟串口。添加后在后台持续运行,断开主连接也不受影响。", NSMakeRect(20, 384, 580, 20))];
        [v addSubview:Label(@"IP", NSMakeRect(20, 350, 24, 22))];
        _vsIP = [Combo(NSMakeRect(46, 346, 200, 28), @[], @"") retain];
        char *raw = GoLocalIPs();
        NSString *ips = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
        if (ips.length) [_vsIP addItemsWithObjectValues:[ips componentsSeparatedByString:@"\n"]];
        [v addSubview:_vsIP];
        [v addSubview:Label(@"端口", NSMakeRect(256, 350, 36, 22))];
        _vsPort = [[NSTextField alloc] initWithFrame:NSMakeRect(296, 346, 80, 28)];
        _vsPort.placeholderString = @"1502"; [v addSubview:_vsPort];
        NSButton *add = [NSButton buttonWithTitle:@"添加映射" target:self action:@selector(addVSerial:)];
        add.frame = NSMakeRect(390, 344, 100, 30); [v addSubview:add];

        NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(20, 56, 580, 276)] autorelease];
        scroll.borderType = NSBezelBorder; scroll.hasVerticalScroller = YES;
        scroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        _vsTable = [[NSTableView alloc] initWithFrame:scroll.contentView.bounds];
        NSTableColumn *c1 = [[[NSTableColumn alloc] initWithIdentifier:@"addr"] autorelease];
        c1.title = @"TCP 端点"; c1.width = 200; [_vsTable addTableColumn:c1];
        NSTableColumn *c2 = [[[NSTableColumn alloc] initWithIdentifier:@"link"] autorelease];
        c2.title = @"虚拟串口设备"; c2.width = 360; [_vsTable addTableColumn:c2];
        _vsTable.dataSource = self;
        _vsTable.usesAlternatingRowBackgroundColors = YES;
        scroll.documentView = _vsTable; [v addSubview:scroll];

        NSButton *del = [NSButton buttonWithTitle:@"停止选中" target:self action:@selector(removeSelectedVSerial:)];
        del.frame = NSMakeRect(20, 18, 100, 30); [v addSubview:del];
        NSButton *copy = [NSButton buttonWithTitle:@"复制设备路径" target:self action:@selector(copyVSerialPath:)];
        copy.frame = NSMakeRect(128, 18, 130, 30); [v addSubview:copy];
        [v addSubview:Label(@"用 screen /路径 115200 或另一个串口工具打开该设备", NSMakeRect(268, 22, 340, 20))];
        [_vsWindow center];
    }
    [_vsWindow makeKeyAndOrderFront:nil];
}

- (void)addVSerial:(id)sender {
    NSString *ip = [_vsIP.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
    NSString *port = [_vsPort.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
    if (!ip.length || port.integerValue <= 0) { [self alert:@"请输入 IP 和有效端口"]; return; }
    NSString *addr = [NSString stringWithFormat:@"%@:%@", ip, port];
    char *raw = GoAddVSerial((char *)addr.UTF8String);
    NSString *res = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    if ([res hasPrefix:@"错误:"]) { [self alert:res]; return; }
    NSArray *f = [res componentsSeparatedByString:@"\x1f"];
    if (f.count < 3) return;
    [_vsList addObject:@{@"id": f[0], @"addr": f[1], @"link": f[2]}];
    [_vsTable reloadData];
    [self appendText:[NSString stringWithFormat:@"[虚拟串口 #%@ 已创建:%@ → %@]\n", f[0], f[1], f[2]]];
}

- (void)removeSelectedVSerial:(id)sender {
    NSInteger row = _vsTable.selectedRow;
    if (row < 0 || row >= (NSInteger)_vsList.count) { [self alert:@"请先选中一行"]; return; }
    NSDictionary *d = _vsList[row];
    GoRemoveVSerial([d[@"id"] intValue]);
    [_vsList removeObjectAtIndex:row];
    [_vsTable reloadData];
    [self appendText:[NSString stringWithFormat:@"[虚拟串口 #%@ 已停止]\n", d[@"id"]]];
}

- (void)copyVSerialPath:(id)sender {
    NSInteger row = _vsTable.selectedRow;
    if (row < 0 || row >= (NSInteger)_vsList.count) { [self alert:@"请先选中一行"]; return; }
    [[NSPasteboard generalPasteboard] clearContents];
    [[NSPasteboard generalPasteboard] setString:_vsList[row][@"link"] forType:NSPasteboardTypeString];
}

- (NSInteger)numberOfRowsInTableView:(NSTableView *)tableView {
    if (tableView == _vsTable) return (NSInteger)_vsList.count;
    if (tableView == _dataTable) return (NSInteger)_visiblePackets.count;
    if (tableView == _connectionsTable) return (NSInteger)_connectionsList.count;
    return 0;
}
- (id)tableView:(NSTableView *)tableView objectValueForTableColumn:(NSTableColumn *)col row:(NSInteger)row {
    if (tableView == _vsTable) return _vsList[row][col.identifier];
    if (tableView == _dataTable) return _visiblePackets[row][col.identifier];
    if (tableView == _connectionsTable) return _connectionsList[row][col.identifier];
    return nil;
}
- (void)tableViewSelectionDidChange:(NSNotification *)notification {
    if ([notification object] != _dataTable) return;
    NSInteger selected = _dataTable.selectedRowIndexes.count;
    __block NSInteger rx = 0, tx = 0, bytes = 0;
    [_dataTable.selectedRowIndexes enumerateIndexesUsingBlock:^(NSUInteger idx, BOOL *stop) {
        NSDictionary *p = _visiblePackets[idx];
        if ([p[@"dir"] isEqualToString:@"RX"]) rx++; else if ([p[@"dir"] isEqualToString:@"TX"]) tx++;
        bytes += [p[@"rawLen"] integerValue];
    }];
    _selectionLabel.stringValue = [NSString stringWithFormat:@"已选择 %ld 条  RX %ld  TX %ld  数据量 %ld B", (long)selected, (long)rx, (long)tx, (long)bytes];
    if (!_detailView) return;
    NSInteger row = _dataTable.selectedRow;
    if (row < 0 || row >= (NSInteger)_visiblePackets.count) { _detailView.string = @""; return; }
    NSDictionary *p = _visiblePackets[row];
    NSString *detail = [NSString stringWithFormat:@"[%@] %@  %@  %@\n协议：%@  状态：%@  响应：%@\nID：%@  来源：%@  连接：%@  链路：%@\nHEX:   %@\nASCII: %@",
        p[@"ts"] ?: @"", p[@"dir"] ?: @"", p[@"len"] ?: @"",
        p[@"kind"] ?: @"", p[@"protocol"] ?: @"", p[@"status"] ?: @"正常", p[@"response"] ?: @"-",
        p[@"id"] ?: @"-", p[@"endpoint"] ?: @"-", p[@"connection_id"] ?: @"-", p[@"leg"] ?: @"-",
        p[@"hex"] ?: @"", p[@"ascii"] ?: @""];
    _detailView.string = detail;
}

- (void)selectAllPackets:(id)sender {
    if (_visiblePackets.count) [_dataTable selectRowIndexes:[NSIndexSet indexSetWithIndexesInRange:NSMakeRange(0, _visiblePackets.count)] byExtendingSelection:NO];
}
- (void)clearPacketSelection:(id)sender { [_dataTable deselectAll:nil]; }
- (void)invertPacketSelection:(id)sender {
    NSMutableIndexSet *indexes = [NSMutableIndexSet indexSet];
    for (NSUInteger i = 0; i < _visiblePackets.count; i++)
        if (![_dataTable.selectedRowIndexes containsIndex:i]) [indexes addIndex:i];
    [_dataTable selectRowIndexes:indexes byExtendingSelection:NO];
}

// addHTTPTextView 在容器里放一个带边框、可滚动的等宽文本框并返回它。
- (NSTextView *)addHTTPTextView:(NSView *)parent frame:(NSRect)frame editable:(BOOL)editable resizeH:(BOOL)resizeH {
    NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:frame] autorelease];
    scroll.borderType = NSBezelBorder; scroll.hasVerticalScroller = YES;
    scroll.autoresizingMask = NSViewWidthSizable | (resizeH ? NSViewHeightSizable : NSViewMinYMargin);
    NSTextView *tv = [[NSTextView alloc] initWithFrame:scroll.contentView.bounds];
    tv.editable = editable;
    tv.automaticQuoteSubstitutionEnabled = NO;
    tv.automaticDashSubstitutionEnabled = NO;
    tv.richText = NO;
    tv.font = [NSFont monospacedSystemFontOfSize:12 weight:NSFontWeightRegular];
    tv.autoresizingMask = NSViewWidthSizable;
    scroll.documentView = tv;
    [parent addSubview:scroll];
    return tv;
}

- (void)openHTTPWorkspace:(id)sender {
    if (!_httpWindow) {
        _httpWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 820, 760)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
            backing:NSBackingStoreBuffered defer:NO];
        _httpWindow.title = @"HTTP 工作区";
        _httpWindow.releasedWhenClosed = NO;
        _httpWindow.contentMinSize = NSMakeSize(760, 640);
        NSView *v = _httpWindow.contentView;

        NSButton *send = [NSButton buttonWithTitle:@"发送请求" target:self action:@selector(httpSend:)];
        send.frame = NSMakeRect(680, 716, 100, 28); send.keyEquivalent = @"\r";
        send.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [v addSubview:send];
        _httpMethod = [[NSPopUpButton alloc] initWithFrame:NSMakeRect(20, 716, 92, 26)];
        [_httpMethod addItemsWithTitles:@[@"GET", @"POST", @"PUT", @"PATCH", @"DELETE", @"HEAD", @"OPTIONS"]];
        _httpMethod.autoresizingMask = NSViewMinYMargin; [v addSubview:_httpMethod];
        _httpURL = [[NSComboBox alloc] initWithFrame:NSMakeRect(118, 716, 554, 26)];
        _httpURL.stringValue = @"http://127.0.0.1:8080/";
        [_httpURL addItemWithObjectValue:@"http://127.0.0.1:8080/"];
        _httpURL.autoresizingMask = NSViewMinYMargin | NSViewWidthSizable; [v addSubview:_httpURL];

        NSTextField *tLabel = Label(@"总超时(s)", NSMakeRect(20, 686, 62, 20)); tLabel.autoresizingMask = NSViewMinYMargin; [v addSubview:tLabel];
        _httpTimeout = [[NSTextField alloc] initWithFrame:NSMakeRect(84, 684, 48, 24)]; _httpTimeout.stringValue = @"30";
        _httpTimeout.autoresizingMask = NSViewMinYMargin; [v addSubview:_httpTimeout];
        NSTextField *cLabel = Label(@"连接超时(s)", NSMakeRect(144, 686, 78, 20)); cLabel.autoresizingMask = NSViewMinYMargin; [v addSubview:cLabel];
        _httpConnect = [[NSTextField alloc] initWithFrame:NSMakeRect(224, 684, 48, 24)]; _httpConnect.stringValue = @"10";
        _httpConnect.autoresizingMask = NSViewMinYMargin; [v addSubview:_httpConnect];
        _httpFollow = [NSButton checkboxWithTitle:@"跟随重定向" target:nil action:nil];
        _httpFollow.state = NSControlStateValueOn; _httpFollow.frame = NSMakeRect(288, 684, 110, 24);
        _httpFollow.autoresizingMask = NSViewMinYMargin; [v addSubview:_httpFollow];
        _httpInsecure = [NSButton checkboxWithTitle:@"跳过 TLS 证书验证" target:nil action:nil];
        _httpInsecure.frame = NSMakeRect(404, 684, 170, 24);
        _httpInsecure.autoresizingMask = NSViewMinYMargin; [v addSubview:_httpInsecure];

        NSTextField *hLabel = Label(@"请求头(每行 Name: Value,可重复)", NSMakeRect(20, 658, 400, 20)); hLabel.textColor = NSColor.secondaryLabelColor; hLabel.autoresizingMask = NSViewMinYMargin; [v addSubview:hLabel];
        _httpHeaders = [self addHTTPTextView:v frame:NSMakeRect(20, 566, 780, 86) editable:YES resizeH:NO];
        _httpHeaders.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;

        NSTextField *bLabel = Label(@"请求体", NSMakeRect(20, 540, 200, 20)); bLabel.textColor = NSColor.secondaryLabelColor; bLabel.autoresizingMask = NSViewMinYMargin; [v addSubview:bLabel];
        _httpBody = [self addHTTPTextView:v frame:NSMakeRect(20, 448, 780, 86) editable:YES resizeH:NO];
        _httpBody.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;

        NSTextField *curlLabel = Label(@"cURL(按 cURL 参数执行,不经过 shell;导出可能含认证信息)", NSMakeRect(20, 422, 520, 20)); curlLabel.textColor = NSColor.secondaryLabelColor; curlLabel.autoresizingMask = NSViewMinYMargin; [v addSubview:curlLabel];
        _httpCurl = [self addHTTPTextView:v frame:NSMakeRect(20, 356, 650, 60) editable:YES resizeH:NO];
        _httpCurl.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;
        // 运行 cURL 走发送请求同一流程,tag 区分请求来源:直接按 cURL 执行,form/文件上传也不丢。
        NSButton *runCurl = [NSButton buttonWithTitle:@"运行 cURL" target:self action:@selector(httpSend:)];
        runCurl.tag = 1; runCurl.frame = NSMakeRect(680, 418, 110, 28); runCurl.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [v addSubview:runCurl];
        NSButton *importCurl = [NSButton buttonWithTitle:@"导入请求" target:self action:@selector(httpImportCurl:)];
        importCurl.frame = NSMakeRect(680, 386, 110, 28); importCurl.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [v addSubview:importCurl];
        NSButton *genCurl = [NSButton buttonWithTitle:@"生成 cURL" target:self action:@selector(httpGenerateCurl:)];
        genCurl.frame = NSMakeRect(680, 352, 110, 28); genCurl.autoresizingMask = NSViewMinYMargin | NSViewMinXMargin; [v addSubview:genCurl];

        _httpPretty = [NSButton checkboxWithTitle:@"格式化 JSON" target:self action:@selector(httpTogglePretty:)];
        _httpPretty.state = NSControlStateValueOn; _httpPretty.frame = NSMakeRect(20, 20, 130, 24);
        _httpPretty.autoresizingMask = NSViewMaxYMargin; [v addSubview:_httpPretty];
        _httpStatus = Label(@"就绪;先在主窗口选择 HTTP 客户端并连接,再发送", NSMakeRect(160, 22, 640, 20));
        _httpStatus.textColor = NSColor.secondaryLabelColor; _httpStatus.autoresizingMask = NSViewMaxYMargin | NSViewWidthSizable; [v addSubview:_httpStatus];

        NSTabView *respTabs = [[[NSTabView alloc] initWithFrame:NSMakeRect(20, 52, 780, 290)] autorelease];
        respTabs.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        NSView *bodyTab = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 760, 260)] autorelease];
        bodyTab.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        _httpRespBody = [self addHTTPTextView:bodyTab frame:NSMakeRect(0, 0, 760, 260) editable:NO resizeH:YES];
        NSTabViewItem *bi = [[[NSTabViewItem alloc] initWithIdentifier:@"rb"] autorelease]; bi.label = @"响应正文"; bi.view = bodyTab; [respTabs addTabViewItem:bi];
        NSView *headTab = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 760, 260)] autorelease];
        headTab.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        _httpRespHeaders = [self addHTTPTextView:headTab frame:NSMakeRect(0, 0, 760, 260) editable:NO resizeH:YES];
        NSTabViewItem *hi = [[[NSTabViewItem alloc] initWithIdentifier:@"rh"] autorelease]; hi.label = @"响应头"; hi.view = headTab; [respTabs addTabViewItem:hi];
        [v addSubview:respTabs];

        [_httpWindow center];
    }
    [_httpWindow makeKeyAndOrderFront:nil];
}

// httpSpecJSON 把当前工作区控件收成请求参数 JSON。
- (NSString *)httpSpecJSON {
    NSDictionary *spec = @{
        @"method": _httpMethod.titleOfSelectedItem ?: @"GET",
        @"url": _httpURL.stringValue ?: @"",
        @"headers": _httpHeaders.string ?: @"",
        @"body": _httpBody.string ?: @"",
        @"timeoutSec": @(_httpTimeout.doubleValue),
        @"connectSec": @(_httpConnect.doubleValue),
        @"follow": @(_httpFollow.state == NSControlStateValueOn),
        @"insecure": @(_httpInsecure.state == NSControlStateValueOn),
    };
    NSData *d = [NSJSONSerialization dataWithJSONObject:spec options:0 error:NULL];
    return [[[NSString alloc] initWithData:d encoding:NSUTF8StringEncoding] autorelease];
}

- (void)httpSend:(id)sender {
    if (_httpSending) return;
    BOOL runCurl = [sender isKindOfClass:[NSButton class]] && [sender tag] == 1;
    if (runCurl && ![_httpCurl.string stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].length) { [self alert:@"请先在 cURL 框粘贴命令"]; return; }
    _httpSending = YES;
    _httpStatus.textColor = NSColor.secondaryLabelColor;
    _httpStatus.stringValue = @"正在请求…";
    NSString *specJSON = runCurl
        ? [[[NSString alloc] initWithData:[NSJSONSerialization dataWithJSONObject:@{@"curl": _httpCurl.string} options:0 error:NULL] encoding:NSUTF8StringEncoding] autorelease]
        : [self httpSpecJSON];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
        char *raw = GoHTTPSend((char *)specJSON.UTF8String);
        NSData *data = [[NSData alloc] initWithBytes:(raw ?: "{}") length:(raw ? strlen(raw) : 2)]; free(raw);
        NSDictionary *r = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL]; [data release];
        NSDictionary *res = [r isKindOfClass:[NSDictionary class]] ? r : @{};
        dispatch_async(dispatch_get_main_queue(), ^{
            _httpSending = NO;
            if (![res[@"ok"] boolValue]) {
                _httpStatus.textColor = NSColor.systemRedColor;
                _httpStatus.stringValue = [NSString stringWithFormat:@"请求失败:%@", res[@"error"] ?: @"未知错误"];
                return;
            }
            [_httpRawBody release];
            [_httpPrettyBody release];
            _httpRawBody = [res[@"rawBody"] ?: @"" copy];
            _httpPrettyBody = [res[@"body"] ?: @"" copy];
            _httpRespHeaders.string = res[@"headers"] ?: @"";
            long code = [res[@"statusCode"] longValue];
            _httpStatus.textColor = (code >= 200 && code < 400) ? NSColor.systemGreenColor : NSColor.systemOrangeColor;
            _httpStatus.stringValue = [NSString stringWithFormat:@"%@ · 耗时 %@ ms · %@ 字节",
                res[@"status"] ?: @"", res[@"durationMs"] ?: @0, humanBytes([res[@"size"] longLongValue])];
            if ([res[@"truncated"] boolValue])
                _httpStatus.stringValue = [_httpStatus.stringValue stringByAppendingString:@" · 正文过大,只读取了前面部分"];
            [self httpTogglePretty:nil];
        });
    });
}

- (void)httpTogglePretty:(id)sender {
    BOOL pretty = _httpPretty.state == NSControlStateValueOn;
    _httpRespBody.string = (pretty ? _httpPrettyBody : _httpRawBody) ?: @"";
}

- (void)httpImportCurl:(id)sender {
    NSString *cmd = _httpCurl.string;
    if (!cmd.length) { [self alert:@"请先在 cURL 框粘贴命令"]; return; }
    char *raw = GoParseCURL((char *)cmd.UTF8String);
    NSData *data = [[NSData alloc] initWithBytes:(raw ?: "{}") length:(raw ? strlen(raw) : 2)]; free(raw);
    NSDictionary *r = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL]; [data release];
    if (![r isKindOfClass:[NSDictionary class]] || ![r[@"ok"] boolValue]) {
        [self alert:[NSString stringWithFormat:@"cURL 解析失败:%@", ([r isKindOfClass:[NSDictionary class]] ? r[@"error"] : nil) ?: @"格式错误"]];
        return;
    }
    NSString *method = r[@"method"] ?: @"GET";
    if ([_httpMethod itemWithTitle:method]) [_httpMethod selectItemWithTitle:method];
    _httpURL.stringValue = r[@"url"] ?: @"";
    _httpHeaders.string = r[@"headers"] ?: @"";
    _httpBody.string = r[@"body"] ?: @"";
    if ([r[@"timeoutSec"] doubleValue] > 0) _httpTimeout.stringValue = [NSString stringWithFormat:@"%g", [r[@"timeoutSec"] doubleValue]];
    if ([r[@"connectSec"] doubleValue] > 0) _httpConnect.stringValue = [NSString stringWithFormat:@"%g", [r[@"connectSec"] doubleValue]];
    _httpFollow.state = [r[@"follow"] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
    _httpInsecure.state = [r[@"insecure"] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
    _httpStatus.textColor = NSColor.secondaryLabelColor;
    _httpStatus.stringValue = r[@"note"] ? r[@"note"] : @"已从 cURL 导入到请求";
}

- (void)httpGenerateCurl:(id)sender {
    char *raw = GoFormatCURL((char *)[self httpSpecJSON].UTF8String);
    NSData *data = [[NSData alloc] initWithBytes:(raw ?: "{}") length:(raw ? strlen(raw) : 2)]; free(raw);
    NSDictionary *r = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL]; [data release];
    if (![r isKindOfClass:[NSDictionary class]] || ![r[@"ok"] boolValue]) {
        [self alert:[NSString stringWithFormat:@"生成 cURL 失败:%@", ([r isKindOfClass:[NSDictionary class]] ? r[@"error"] : nil) ?: @"未知错误"]];
        return;
    }
    _httpCurl.string = r[@"curl"] ?: @"";
    _httpStatus.textColor = NSColor.secondaryLabelColor;
    _httpStatus.stringValue = @"已生成 cURL(可能含认证信息,请勿随意分享)";
}

- (void)openMonitor:(id)sender {
    if (!_monitorWindow) {
        _monitorWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 800, 500)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
            backing:NSBackingStoreBuffered defer:NO];
        _monitorWindow.title = @"实时数据监控";
        _monitorWindow.contentMinSize = NSMakeSize(800, 500);
        _monitorWindow.releasedWhenClosed = NO;
        NSView *view = _monitorWindow.contentView;
        _monitorHexToggle = [NSButton checkboxWithTitle:@"HEX" target:self action:@selector(monitorViewChanged:)];
        _monitorHexToggle.state = NSControlStateValueOn;
        _monitorHexToggle.frame = NSMakeRect(20, 462, 60, 24); [view addSubview:_monitorHexToggle];
        _monitorFilter = [[NSTextField alloc] initWithFrame:NSMakeRect(86, 460, 200, 26)];
        [_monitorFilter.cell setPlaceholderString:@"过滤:关键字/RX/TX"];
        _monitorFilter.target = self; _monitorFilter.action = @selector(monitorViewChanged:);
        ((NSTextFieldCell *)_monitorFilter.cell).sendsActionOnEndEditing = YES;
        [view addSubview:_monitorFilter];
        NSButton *database = [NSButton buttonWithTitle:@"数据库位置" target:self action:@selector(revealDatabase:)];
        database.frame = NSMakeRect(350, 460, 120, 30); database.autoresizingMask = NSViewMinXMargin; [view addSubview:database];
        NSButton *pause = [NSButton buttonWithTitle:@"暂停滚动" target:self action:@selector(toggleMonitorPause:)];
        pause.frame = NSMakeRect(480, 460, 100, 30); pause.autoresizingMask = NSViewMinXMargin; [view addSubview:pause];
        NSButton *clear = [NSButton buttonWithTitle:@"清空" target:self action:@selector(clearMonitor:)];
        clear.frame = NSMakeRect(590, 460, 90, 30); clear.autoresizingMask = NSViewMinXMargin; [view addSubview:clear];
        NSButton *export = [NSButton buttonWithTitle:@"导出" target:self action:@selector(exportMonitor:)];
        export.frame = NSMakeRect(690, 460, 90, 30); export.autoresizingMask = NSViewMinXMargin; [view addSubview:export];
        NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(20, 20, 760, 430)] autorelease];
        scroll.borderType = NSBezelBorder; scroll.hasVerticalScroller = YES;
        scroll.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        _monitorLog = [[NSTextView alloc] initWithFrame:scroll.contentView.bounds];
        _monitorLog.editable = NO; _monitorLog.font = [NSFont monospacedSystemFontOfSize:13 weight:NSFontWeightRegular];
        _monitorLog.autoresizingMask = NSViewWidthSizable; scroll.documentView = _monitorLog; [view addSubview:scroll];
        [_monitorWindow center];
    }
    [self renderMonitor];
    [_monitorWindow makeKeyAndOrderFront:nil];
}

- (void)toggleMonitorPause:(NSButton *)sender {
    _monitorPaused = !_monitorPaused;
    sender.title = _monitorPaused ? @"继续滚动" : @"暂停滚动";
    if (!_monitorPaused) [_monitorLog scrollRangeToVisible:NSMakeRange(_monitorLog.string.length, 0)];
}

- (void)clearMonitor:(id)sender {
    [_monitorEntries removeAllObjects];
    [_monitorPending removeAllObjects];
    [_monitorLog setString:@""];
}

// monitorViewChanged: 过滤词或 HEX/ASCII 变化时整表重绘。
- (void)monitorViewChanged:(id)sender { [self renderMonitor]; }

// monitorLineForEntry: 把一条报文按当前 HEX/ASCII 模式格式化成一行。
- (NSString *)monitorLineForEntry:(NSDictionary *)e {
    BOOL hex = _monitorHexToggle.state == NSControlStateValueOn;
    NSString *payload = hex ? (e[@"hex"] ?: @"") : (e[@"ascii"] ?: @"");
    return [NSString stringWithFormat:@"[%@ %@ %@ %@] %@\n",
        e[@"ts"] ?: @"", e[@"dir"] ?: @"", e[@"connection_id"] ?: @"", e[@"source"] ?: @"", payload];
}

// monitorEntryMatches: 关键字对方向/来源/HEX/ASCII 任一命中即显示;空过滤全显示。
- (BOOL)monitorEntryMatches:(NSDictionary *)e filter:(NSString *)kw {
    if (!kw.length) return YES;
    for (NSString *key in @[@"dir", @"source", @"connection_id", @"hex", @"ascii"]) {
        NSString *v = e[key];
        if ([v isKindOfClass:[NSString class]] && [v.lowercaseString containsString:kw]) return YES;
    }
    return NO;
}

- (void)renderMonitor {
    if (!_monitorLog) return;
    // 从最新往回取,攒够字符上限即停,避免大包时一次拼出十几 MB 文本卡住界面。
    NSString *kw = _monitorFilter.stringValue.lowercaseString;
    NSMutableArray *lines = [NSMutableArray array];
    NSUInteger total = 0;
    for (NSDictionary *e in [_monitorEntries reverseObjectEnumerator]) {
        if (![self monitorEntryMatches:e filter:kw]) continue;
        NSString *line = [self monitorLineForEntry:e];
        if (total + line.length > kMonitorMaxChars && lines.count) break;
        [lines addObject:line];
        total += line.length;
    }
    NSMutableString *out = [NSMutableString stringWithCapacity:total];
    for (NSString *line in [lines reverseObjectEnumerator]) [out appendString:line];
    [_monitorLog setString:out];
    [_monitorPending removeAllObjects];
    if (!_monitorPaused) [_monitorLog scrollRangeToVisible:NSMakeRange(_monitorLog.string.length, 0)];
}

// appendMonitorEntry: 每条报文进入监控缓存(限长),排定一次批量刷新而非逐条重绘。
- (void)appendMonitorEntry:(NSDictionary *)entry {
    if (!_monitorEntries) _monitorEntries = [[NSMutableArray alloc] init];
    if (!_monitorPending) _monitorPending = [[NSMutableArray alloc] init];
    [_monitorEntries addObject:entry];
    if (_monitorEntries.count > kMonitorMaxEntries)
        [_monitorEntries removeObjectsInRange:NSMakeRange(0, _monitorEntries.count - kMonitorMaxEntries)];
    [_monitorPending addObject:entry];
    if (_monitorFlushScheduled) return;
    _monitorFlushScheduled = YES;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.12 * NSEC_PER_SEC)),
        dispatch_get_main_queue(), ^{ [self flushMonitor]; });
}

- (void)flushMonitor {
    _monitorFlushScheduled = NO;
    if (!_monitorLog || _monitorPending.count == 0) { [_monitorPending removeAllObjects]; return; }
    NSString *kw = _monitorFilter.stringValue.lowercaseString;
    NSMutableString *chunk = [NSMutableString string];
    for (NSDictionary *e in _monitorPending)
        if ([self monitorEntryMatches:e filter:kw]) [chunk appendString:[self monitorLineForEntry:e]];
    [_monitorPending removeAllObjects];
    if (chunk.length) {
        [_monitorLog.textStorage appendAttributedString:[[[NSAttributedString alloc] initWithString:chunk] autorelease]];
        capTextView(_monitorLog, kMonitorMaxChars);
        if (!_monitorPaused) [_monitorLog scrollRangeToVisible:NSMakeRange(_monitorLog.string.length, 0)];
    }
}
- (void)revealDatabase:(id)sender {
    char *raw = GoDatabaseInfo();
    NSString *path = [NSString stringWithUTF8String:raw ?: ""]; free(raw);
    BOOL isDirectory = NO;
    if ([path hasPrefix:@"错误:"] || ![[NSFileManager defaultManager] fileExistsAtPath:path isDirectory:&isDirectory] || !isDirectory) {
        [self alert:path.length ? [NSString stringWithFormat:@"数据库目录不存在：%@", path] : @"数据库目录不可用"]; return;
    }
    [[NSWorkspace sharedWorkspace] activateFileViewerSelectingURLs:@[[NSURL fileURLWithPath:path]]];
}
// logLevelColor 按内容粗判日志级别上色:错误红、连接/成功类绿,其余默认。
static NSColor *logLevelColor(NSString *text) {
    for (NSString *k in @[@"错误", @"失败", @"无法", @"异常", @"error", @"Error"])
        if ([text containsString:k]) return [NSColor systemRedColor];
    for (NSString *k in @[@"已连接", @"已启动", @"正在监听", @"成功", @"已就绪", @"已创建"])
        if ([text containsString:k]) return [NSColor systemGreenColor];
    return [NSColor labelColor];
}

// capTextView 把文本框裁到上限以内,按行边界裁,并多裁 20% 避免每次追加都触发。
static void capTextView(NSTextView *tv, NSUInteger limit) {
    NSUInteger len = tv.textStorage.length;
    if (len <= limit) return;
    NSUInteger cut = len - limit + limit / 5;
    if (cut > len) cut = len;
    NSString *s = tv.string;
    NSRange scan = NSMakeRange(cut, MIN((NSUInteger)2000, len - cut));
    NSRange nl = [s rangeOfString:@"\n" options:0 range:scan];
    if (nl.location != NSNotFound) cut = nl.location + 1;
    [tv.textStorage deleteCharactersInRange:NSMakeRange(0, cut)];
}

- (void)appendLogText:(NSString *)text {
    if (!_sysLog) return;
    NSString *msg = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if (!msg.length) return;
    static NSDateFormatter *fmt;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ fmt = [[NSDateFormatter alloc] init]; fmt.dateFormat = @"HH:mm:ss.SSS"; });
    NSString *line = [NSString stringWithFormat:@"%@  %@\n", [fmt stringFromDate:[NSDate date]], msg];
    NSDictionary *attrs = @{NSForegroundColorAttributeName: logLevelColor(msg), NSFontAttributeName: _sysLog.font};
    [_sysLog.textStorage appendAttributedString:[[[NSAttributedString alloc] initWithString:line attributes:attrs] autorelease]];
    capTextView(_sysLog, 200000);
    [_sysLog scrollRangeToVisible:NSMakeRange(_sysLog.string.length, 0)];
}

- (void)clearLog:(id)sender { [_sysLog setString:@""]; }
- (void)copyLog:(id)sender {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    [pb setString:(_sysLog.string ?: @"") forType:NSPasteboardTypeString];
}
- (void)exportSysLog:(id)sender {
    [self saveText:_sysLog.string prefix:@"CommBox-日志" window:_window];
}

- (void)clear:(id)sender {
    [_packets removeAllObjects];
    [_visiblePackets removeAllObjects];
    [_dataTable reloadData];
    [_dataTable deselectAll:nil];
    [self tableViewSelectionDidChange:[NSNotification notificationWithName:@"selection" object:_dataTable]];
    _rxCount = 0; _txCount = 0;
    _displayBufferedCount = 0;
    if (_displayPaused) _displayPauseButton.title = @"继续显示";
    [self updatePacketStats];
}
- (void)saveText:(NSString *)text prefix:(NSString *)prefix window:(NSWindow *)window {
    NSSavePanel *panel = [NSSavePanel savePanel];
    NSDateFormatter *formatter = [[[NSDateFormatter alloc] init] autorelease];
    formatter.dateFormat = @"yyyyMMdd-HHmmss";
    panel.nameFieldStringValue = [NSString stringWithFormat:@"%@-%@.txt", prefix, [formatter stringFromDate:[NSDate date]]];
    [panel beginSheetModalForWindow:window completionHandler:^(NSModalResponse result) {
        if (result != NSModalResponseOK) return;
        NSError *error = nil;
        if (![text writeToURL:panel.URL atomically:YES encoding:NSUTF8StringEncoding error:&error])
            [self alert:[@"导出失败：" stringByAppendingString:error.localizedDescription]];
    }];
}

- (void)exportLog:(id)sender {
    NSMutableString *out = [NSMutableString string];
    for (NSDictionary *p in _visiblePackets) {
        [out appendFormat:@"[%@ %@] %@\n", p[@"ts"], p[@"dir"], p[@"hex"]];
    }
    [self saveText:out prefix:@"serial-log" window:_window];
}
- (void)exportMonitor:(id)sender { [self saveText:_monitorLog.string prefix:@"monitor-data" window:_monitorWindow]; }
- (void)appendText:(NSString *)text {
    // 系统消息统一输出到日志 Tab
    [self appendLogText:text];
}

- (void)applyFilter {
    NSHashTable *selectedPackets = [NSHashTable hashTableWithOptions:NSPointerFunctionsObjectPointerPersonality];
    [_dataTable.selectedRowIndexes enumerateIndexesUsingBlock:^(NSUInteger idx, BOOL *stop) {
        if (idx < _visiblePackets.count) [selectedPackets addObject:_visiblePackets[idx]];
    }];
    [_dataTable deselectAll:nil];
    NSString *kw = [_searchField.stringValue lowercaseString];
    NSString *dir = _dirFilter ? _dirFilter.titleOfSelectedItem : @"全部";
    NSString *type = _typeFilter ? _typeFilter.titleOfSelectedItem : @"全部";
    NSInteger length = _lengthFilter.indexOfSelectedItem;
    NSInteger timeRange = _timeFilter.indexOfSelectedItem;
    NSTimeInterval since = 0;
    if (timeRange == 1) since = [NSDate date].timeIntervalSince1970 - 60;
    else if (timeRange == 2) since = [NSDate date].timeIntervalSince1970 - 300;
    else if (timeRange == 3) since = [NSDate date].timeIntervalSince1970 - 1800;
    [_visiblePackets removeAllObjects];
    for (NSDictionary *p in _packets) {
        if (since > 0 && [p[@"epoch"] doubleValue] < since) continue;
        if (_dirFilter.indexOfSelectedItem > 0 && ![p[@"dir"] isEqualToString:dir]) continue;
        if (_typeFilter.indexOfSelectedItem > 0 && ![p[@"kind"] isEqualToString:type]) continue;
        NSInteger bytes = [p[@"rawLen"] integerValue];
        if (length == 1 && (bytes < 1 || bytes > 8)) continue;
        if (length == 2 && (bytes < 9 || bytes > 64)) continue;
        if (length == 3 && bytes < 65) continue;
        if (kw.length) {
            if (![[p[@"hex"] lowercaseString] containsString:kw] &&
                ![[p[@"ascii"] lowercaseString] containsString:kw]) continue;
        }
        [_visiblePackets addObject:p];
    }
    [_dataTable reloadData];
    NSMutableIndexSet *selection = [NSMutableIndexSet indexSet];
    [_visiblePackets enumerateObjectsUsingBlock:^(id packet, NSUInteger idx, BOOL *stop) {
        if ([selectedPackets containsObject:packet]) [selection addIndex:idx];
    }];
    [_dataTable selectRowIndexes:selection byExtendingSelection:NO];
    [self tableViewSelectionDidChange:[NSNotification notificationWithName:@"selection" object:_dataTable]];
    if (_visiblePackets.count > 0)
        [_dataTable scrollRowToVisible:(NSInteger)_visiblePackets.count - 1];
}

- (void)clearFilter {
    _searchField.stringValue = @"";
    if (_dirFilter) [_dirFilter selectItemAtIndex:0];
    if (_typeFilter) [_typeFilter selectItemAtIndex:0];
    if (_lengthFilter) [_lengthFilter selectItemAtIndex:0];
    if (_timeFilter) [_timeFilter selectItemAtIndex:0];
    [self applyFilter];
}
- (void)controlTextDidChange:(NSNotification *)notification {
    if (notification.object == _searchField) [self applyFilter];
    else if (notification.object == _connTargetInput) [self validateTargetSend];
}
- (void)updatePacketStats {
    if (!_statsLabel) return;
    _statsLabel.stringValue = [NSString stringWithFormat:@"RX %ld包  TX %ld包", (long)_rxCount, (long)_txCount];
}

- (void)addPacketWithTS:(NSString *)ts dir:(NSString *)dir hex:(NSString *)hex ascii:(NSString *)ascii kind:(NSString *)kind len:(NSInteger)len {
    NSString *protocol = _mode.titleOfSelectedItem ?: @"未知";
    NSString *status = @"正常";
    if ([protocol isEqualToString:@"串口"] || [protocol isEqualToString:@"串口服务器"]) {
        NSArray *tokens = [hex componentsSeparatedByString:@" "];
        if (tokens.count > 1 && (strtoul([tokens[1] UTF8String], NULL, 16) & 0x80)) status = @"异常";
    }
    NSDictionary *p = @{
        @"ts": ts, @"dir": dir, @"hex": hex, @"ascii": ascii,
        @"kind": kind, @"protocol": protocol, @"status": status, @"response": @"-", @"rawLen": @(len),
        @"len": [NSString stringWithFormat:@"%ld B", (long)len],
        @"epoch": @([NSDate date].timeIntervalSince1970)
    };
    if ([dir isEqualToString:@"RX"]) _rxCount++;
    else if ([dir isEqualToString:@"TX"]) _txCount++;
    [self updatePacketStats];
    [_packets addObject:p];
    if (_packets.count > 10000) {
        [_packets removeObjectsInRange:NSMakeRange(0, _packets.count - 8000)];
    }
    [self applyFilter];
}

// 结构化报文直接来自引擎回调，已含 id / 连接来源 / 协议等字段。
- (void)addPacketModel:(NSDictionary *)model {
    if (model.count == 0) return;
    NSString *dir = model[@"dir"];
    if ([dir isEqualToString:@"RX"]) _rxCount++;
    else if ([dir isEqualToString:@"TX"]) _txCount++;
    [self updatePacketStats];
    [_packets addObject:model];
    if (_packets.count > 10000) {
        [_packets removeObjectsInRange:NSMakeRange(0, _packets.count - 8000)];
    }
    // 暂停显示时仅冻结表格：报文仍进入 _packets（接收与入库由引擎保证继续）。
    if (_displayPaused) {
        _displayBufferedCount++;
        _displayPauseButton.title = [NSString stringWithFormat:@"继续显示(%ld)", (long)_displayBufferedCount];
        return;
    }
    [self applyFilter];
}

- (void)toggleDisplayPause:(NSButton *)sender {
    _displayPaused = !_displayPaused;
    if (_displayPaused) {
        _displayBufferedCount = 0;
        _displayPauseButton.title = @"继续显示";
    } else {
        _displayBufferedCount = 0;
        _displayPauseButton.title = @"暂停显示";
        [self applyFilter];  // 恢复后一次性补齐暂停期间到达的报文
    }
}

- (void)copyPacketHex:(id)sender {
    NSInteger row = _dataTable.clickedRow;
    if (row < 0 || row >= (NSInteger)_visiblePackets.count) return;
    [[NSPasteboard generalPasteboard] clearContents];
    [[NSPasteboard generalPasteboard] setString:_visiblePackets[row][@"hex"] forType:NSPasteboardTypeString];
}

- (void)copyPacketASCII:(id)sender {
    NSInteger row = _dataTable.clickedRow;
    if (row < 0 || row >= (NSInteger)_visiblePackets.count) return;
    [[NSPasteboard generalPasteboard] clearContents];
    [[NSPasteboard generalPasteboard] setString:_visiblePackets[row][@"ascii"] forType:NSPasteboardTypeString];
}

- (void)copyPacketAll:(id)sender {
    NSInteger row = _dataTable.clickedRow;
    if (row < 0 || row >= (NSInteger)_visiblePackets.count) return;
    NSDictionary *p = _visiblePackets[row];
    NSString *line = [NSString stringWithFormat:@"[%@ %@] %@ | %@", p[@"ts"], p[@"dir"], p[@"hex"], p[@"ascii"]];
    [[NSPasteboard generalPasteboard] clearContents];
    [[NSPasteboard generalPasteboard] setString:line forType:NSPasteboardTypeString];
}

- (void)analyzeSelected:(id)sender {
    if (!_dataTable.selectedRowIndexes.count) { [self alert:@"请先选择报文"]; return; }
    [_analysisScope selectItemWithTitle:@"选中数据"];
    [self openAnalysisCenter:nil];
    [self runLocalAnalysis:nil];
}

- (void)aiAnalyzeSelected:(id)sender {
    NSIndexSet *rows = _dataTable.selectedRowIndexes;
    if (!rows.count) { [self alert:@"请先选择报文"]; return; }
    NSMutableString *input = [NSMutableString string];
    NSString *conn = [self connectionInfoLine];
    if (conn.length) [input appendFormat:@"%@\n\n", conn];
    [rows enumerateIndexesUsingBlock:^(NSUInteger idx, BOOL *stop) {
        [input appendFormat:@"%@ %@\n", _visiblePackets[idx][@"dir"] ?: @"", _visiblePackets[idx][@"hex"] ?: @""];
    }];
    [self runAIPacketAnalysisWithInput:input title:@"AI 深度分析（选中报文）"];
}

- (void)analyzePacket:(id)sender {
    NSInteger row = _dataTable.clickedRow;
    if (row < 0 || row >= (NSInteger)_visiblePackets.count) return;
    NSDictionary *p = _visiblePackets[row];
    char *raw = GoAnalyzePacket((char *)[_mode.titleOfSelectedItem UTF8String], (char *)[p[@"hex"] UTF8String]);
    NSString *result = [NSString stringWithFormat:@"\n%@", [NSString stringWithUTF8String:raw ?: "分析失败"]];
    free(raw);
    if (_detailView) {
        _detailView.string = [_detailView.string stringByAppendingString:result];
        [_detailView scrollRangeToVisible:NSMakeRange(_detailView.string.length, 0)];
    }
}

- (void)alert:(NSString *)message {
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = @"CommBox"; alert.informativeText = message; [alert runModal];
}
- (BOOL)windowShouldClose:(NSWindow *)sender {
    [sender orderOut:nil];  // 关闭窗口仅隐藏,后台运行(连接/虚拟串口保持)
    return NO;
}
- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag {
    [_window makeKeyAndOrderFront:nil];
    return YES;
}
- (void)applicationWillTerminate:(NSNotification *)note {
    [_aiPollTimer invalidate];
    if (_aiStreamID) GoAIStopStream(_aiStreamID);
    [self stopTimer];
    GoDisconnect();
}
@end

void UIAppend(const char *text) {
    NSString *value = [[NSString alloc] initWithUTF8String:text ?: ""];
    dispatch_async(dispatch_get_main_queue(), ^{ [(AppDelegate *)NSApp.delegate appendLogText:value]; });
    [value release];
}

void UIUpdateProgress(long long done, long long total) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [(AppDelegate *)NSApp.delegate updateDownloadProgress:done total:total];
    });
}

void UIAddPacket(const char *ts, const char *dir, const char *hex, const char *ascii, const char *kind, int len) {
    NSString *nts    = [[NSString alloc] initWithUTF8String:ts    ?: ""];
    NSString *ndir   = [[NSString alloc] initWithUTF8String:dir   ?: ""];
    NSString *nhex   = [[NSString alloc] initWithUTF8String:hex   ?: ""];
    NSString *nascii = [[NSString alloc] initWithUTF8String:ascii ?: ""];
    NSString *nkind  = [[NSString alloc] initWithUTF8String:kind  ?: ""];
    NSInteger nlen = len;
    dispatch_async(dispatch_get_main_queue(), ^{
        [(AppDelegate *)NSApp.delegate addPacketWithTS:nts dir:ndir hex:nhex ascii:nascii kind:nkind len:nlen];
        [nts release]; [ndir release]; [nhex release]; [nascii release]; [nkind release];
    });
}

void UIAddPacketJSON(const char *json) {
    NSData *data = [[NSData alloc] initWithBytes:(json ?: "") length:(json ? strlen(json) : 0)];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSDictionary *model = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        if ([model isKindOfClass:[NSDictionary class]])
            [(AppDelegate *)NSApp.delegate addPacketModel:model];
        [data release];
    });
}

void UIAppendLog(const char *text) {
    NSString *value = [[NSString alloc] initWithUTF8String:text ?: ""];
    dispatch_async(dispatch_get_main_queue(), ^{ [(AppDelegate *)NSApp.delegate appendLogText:value]; });
    [value release];
}

void UIMonitorAppendJSON(const char *json) {
    NSData *data = [[NSData alloc] initWithBytes:(json ?: "") length:(json ? strlen(json) : 0)];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSDictionary *entry = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
        if ([entry isKindOfClass:[NSDictionary class]])
            [(AppDelegate *)NSApp.delegate appendMonitorEntry:entry];
        [data release];
    });
}

void UIConnectionClosed(unsigned long long epoch) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [(AppDelegate *)NSApp.delegate connectionClosed:epoch];
    });
}

void UILoopDone(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ [(AppDelegate *)NSApp.delegate loopDone]; });
}

void RunApp(void) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        app.activationPolicy = NSApplicationActivationPolicyRegular;
        NSString *icnsPath = [[NSBundle mainBundle] pathForResource:@"CommBox" ofType:@"icns"];
        if (icnsPath) {
            NSImage *icon = [[[NSImage alloc] initWithContentsOfFile:icnsPath] autorelease];
            if (icon) { [app setApplicationIconImage:icon]; }
        }
        AppDelegate *delegate = [[AppDelegate alloc] init];
        app.delegate = delegate;
        [app run];
        [delegate release];
    }
}
