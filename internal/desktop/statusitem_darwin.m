//go:build darwin

#import <Cocoa/Cocoa.h>
#import <dispatch/dispatch.h>

@class FlankerPopoverViewController;
@class FlankerStatusItemTarget;

extern void flankerStatusItemOpen(void);
extern void flankerStatusItemSettings(void);
extern void flankerStatusItemAbout(void);
extern void flankerStatusItemQuit(void);
extern void flankerPopoverRefresh(void);
extern void flankerPopoverQuickAdd(char *title);
extern void flankerPopoverOpenWindow(void);
extern void flankerPopoverOpenTodos(void);
extern void flankerPopoverOpenSettings(void);
extern void flankerPopoverOpenTodo(char *todoID);

static NSStatusItem *flankerStatusItem = nil;
static NSMenu *flankerStatusMenu = nil;
static NSPopover *flankerPopover = nil;
static NSTimeInterval flankerPopoverLastClosedAt = 0;
static BOOL flankerShowingStatusMenu = NO;
static BOOL flankerPopoverPendingShow = NO;
static FlankerStatusItemTarget *flankerStatusTarget = nil;
static FlankerPopoverViewController *flankerPopoverViewController = nil;

@interface FlankerCardView : NSView
@end

@implementation FlankerCardView

- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (self) {
        self.wantsLayer = YES;
        self.layer.cornerRadius = 8;
        self.layer.borderWidth = 1;
        self.layer.backgroundColor = [[NSColor.controlBackgroundColor colorWithAlphaComponent:0.65] CGColor];
        self.layer.borderColor = [NSColor.gridColor CGColor];
    }
    return self;
}

@end

@interface FlankerPopoverViewController : NSViewController <NSTextFieldDelegate>
@property (nonatomic, strong) NSTextField *connectionLabel;
@property (nonatomic, strong) NSTextField *incompleteValueLabel;
@property (nonatomic, strong) NSTextField *todayValueLabel;
@property (nonatomic, strong) NSTextField *overdueValueLabel;
@property (nonatomic, strong) NSTextField *quickAddField;
@property (nonatomic, strong) NSTextField *feedbackLabel;
@property (nonatomic, strong) NSTextField *emptyLabel;
@property (nonatomic, strong) NSTextField *errorLabel;
@property (nonatomic, strong) NSButton *viewAllButton;
@property (nonatomic, strong) NSStackView *contentStack;
@property (nonatomic, strong) NSStackView *rowsStack;
@property (nonatomic, strong) FlankerCardView *rowsCard;
@property (nonatomic, assign) BOOL hasSnapshot;
- (void)prepareForDisplay;
- (void)applySnapshotJSON:(NSString *)json;
- (void)handleQuickAddResult:(NSArray *)result;
- (void)finishPendingDisplay;
@end

@implementation FlankerPopoverViewController

- (instancetype)init {
    self = [super initWithNibName:nil bundle:nil];
    if (self) {
        self.preferredContentSize = NSMakeSize(360.0, 300.0);
    }
    return self;
}

- (void)loadView {
    NSView *root = [[NSView alloc] initWithFrame:NSMakeRect(0.0, 0.0, 360.0, 300.0)];
    root.wantsLayer = YES;
    root.layer.backgroundColor = [NSColor.clearColor CGColor];
    self.view = root;

    self.contentStack = [[NSStackView alloc] initWithFrame:NSZeroRect];
    self.contentStack.translatesAutoresizingMaskIntoConstraints = NO;
    self.contentStack.orientation = NSUserInterfaceLayoutOrientationVertical;
    self.contentStack.alignment = NSLayoutAttributeLeading;
    self.contentStack.spacing = 12.0;
    self.contentStack.detachesHiddenViews = YES;
    [root addSubview:self.contentStack];

    [NSLayoutConstraint activateConstraints:@[
        [self.contentStack.leadingAnchor constraintEqualToAnchor:root.leadingAnchor constant:16.0],
        [self.contentStack.trailingAnchor constraintEqualToAnchor:root.trailingAnchor constant:-16.0],
        [self.contentStack.topAnchor constraintEqualToAnchor:root.topAnchor constant:14.0],
    ]];

    [self buildHeader];
    [self buildMetrics];
    [self buildQuickAdd];
    [self buildSectionHeader];
    [self buildErrorLabelIfNeeded];
    [self buildRows];
    [self buildFooter];
    [self updatePopoverSize];
}

- (void)addFullWidthArrangedSubview:(NSView *)view {
    view.translatesAutoresizingMaskIntoConstraints = NO;
    [self.contentStack addArrangedSubview:view];
    [[view.widthAnchor constraintEqualToAnchor:self.contentStack.widthAnchor] setActive:YES];
}

- (void)buildHeader {
    NSImageView *iconView = [[NSImageView alloc] initWithFrame:NSZeroRect];
    iconView.image = NSApp.applicationIconImage;
    iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    iconView.translatesAutoresizingMaskIntoConstraints = NO;
    [[iconView.widthAnchor constraintEqualToConstant:20.0] setActive:YES];
    [[iconView.heightAnchor constraintEqualToConstant:20.0] setActive:YES];

    NSTextField *brandLabel = [NSTextField labelWithString:@"Flanker"];
    brandLabel.font = [NSFont systemFontOfSize:14.0 weight:NSFontWeightSemibold];
    brandLabel.textColor = NSColor.labelColor;

    self.connectionLabel = [NSTextField labelWithString:@"● 正在连接…"];
    self.connectionLabel.font = [NSFont systemFontOfSize:11.0];
    self.connectionLabel.textColor = NSColor.secondaryLabelColor;

    NSView *spacer = [[NSView alloc] initWithFrame:NSZeroRect];
    [spacer setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [spacer setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
    [[spacer.widthAnchor constraintGreaterThanOrEqualToConstant:8.0] setActive:YES];

    NSButton *settingsButton;
    if (@available(macOS 11.0, *)) {
        NSImage *gear = [NSImage imageWithSystemSymbolName:@"gearshape" accessibilityDescription:@"设置"];
        settingsButton = [NSButton buttonWithImage:gear target:self action:@selector(openSettingsFromPopover:)];
        settingsButton.bordered = NO;
        settingsButton.imageScaling = NSImageScaleProportionallyDown;
        [[settingsButton.widthAnchor constraintEqualToConstant:26.0] setActive:YES];
        [[settingsButton.heightAnchor constraintEqualToConstant:24.0] setActive:YES];
    } else {
        settingsButton = [NSButton buttonWithTitle:@"设置" target:self action:@selector(openSettingsFromPopover:)];
        settingsButton.bordered = NO;
        settingsButton.font = [NSFont systemFontOfSize:12.0];
    }
    settingsButton.toolTip = @"设置";
    settingsButton.accessibilityLabel = @"设置";

    NSStackView *header = [NSStackView stackViewWithViews:@[
        iconView, brandLabel, self.connectionLabel, spacer, settingsButton,
    ]];
    header.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    header.alignment = NSLayoutAttributeCenterY;
    header.spacing = 7.0;
    [self addFullWidthArrangedSubview:header];
}

- (NSView *)metricCardWithTitle:(NSString *)title valueLabel:(NSTextField **)valueLabel {
    FlankerCardView *card = [[FlankerCardView alloc] initWithFrame:NSZeroRect];
    card.translatesAutoresizingMaskIntoConstraints = NO;

    NSTextField *titleLabel = [NSTextField labelWithString:title];
    titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
    titleLabel.font = [NSFont systemFontOfSize:11.0];
    titleLabel.textColor = NSColor.secondaryLabelColor;

    NSTextField *value = [NSTextField labelWithString:@"—"];
    value.translatesAutoresizingMaskIntoConstraints = NO;
    value.font = [NSFont monospacedDigitSystemFontOfSize:21.0 weight:NSFontWeightSemibold];
    value.textColor = NSColor.labelColor;

    [card addSubview:titleLabel];
    [card addSubview:value];
    [NSLayoutConstraint activateConstraints:@[
        [card.heightAnchor constraintEqualToConstant:60.0],
        [titleLabel.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:10.0],
        [titleLabel.topAnchor constraintEqualToAnchor:card.topAnchor constant:8.0],
        [value.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:10.0],
        [value.topAnchor constraintEqualToAnchor:titleLabel.bottomAnchor constant:1.0],
    ]];
    *valueLabel = value;
    return card;
}

- (void)buildMetrics {
    NSTextField *incompleteValue = nil;
    NSTextField *todayValue = nil;
    NSTextField *overdueValue = nil;
    NSView *incompleteCard = [self metricCardWithTitle:@"未完成" valueLabel:&incompleteValue];
    NSView *todayCard = [self metricCardWithTitle:@"今天" valueLabel:&todayValue];
    NSView *overdueCard = [self metricCardWithTitle:@"已逾期" valueLabel:&overdueValue];
    self.incompleteValueLabel = incompleteValue;
    self.todayValueLabel = todayValue;
    self.overdueValueLabel = overdueValue;

    NSStackView *metrics = [NSStackView stackViewWithViews:@[incompleteCard, todayCard, overdueCard]];
    metrics.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    metrics.alignment = NSLayoutAttributeCenterY;
    metrics.spacing = 8.0;
    metrics.distribution = NSStackViewDistributionFillEqually;
    [[metrics.heightAnchor constraintEqualToConstant:60.0] setActive:YES];
    [self addFullWidthArrangedSubview:metrics];
}

- (void)buildQuickAdd {
    self.quickAddField = [[NSTextField alloc] initWithFrame:NSZeroRect];
    self.quickAddField.translatesAutoresizingMaskIntoConstraints = NO;
    self.quickAddField.placeholderString = @"记一条待办，回车创建…";
    self.quickAddField.font = [NSFont systemFontOfSize:13.0];
    self.quickAddField.target = self;
    self.quickAddField.action = @selector(quickAddSubmitted:);
    self.quickAddField.delegate = self;
    self.quickAddField.bezelStyle = NSTextFieldRoundedBezel;
    self.quickAddField.focusRingType = NSFocusRingTypeExterior;
    self.quickAddField.accessibilityLabel = @"快速记录待办";
    [[self.quickAddField.heightAnchor constraintEqualToConstant:34.0] setActive:YES];
    [self addFullWidthArrangedSubview:self.quickAddField];

    self.feedbackLabel = [NSTextField labelWithString:@""];
    self.feedbackLabel.font = [NSFont systemFontOfSize:11.0];
    self.feedbackLabel.textColor = NSColor.systemRedColor;
    self.feedbackLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    self.feedbackLabel.maximumNumberOfLines = 1;
    self.feedbackLabel.hidden = YES;
    [self addFullWidthArrangedSubview:self.feedbackLabel];
}

- (NSButton *)linkButtonWithTitle:(NSString *)title action:(SEL)action {
    NSButton *button = [NSButton buttonWithTitle:title target:self action:action];
    button.bordered = NO;
    button.font = [NSFont systemFontOfSize:11.0 weight:NSFontWeightMedium];
    NSMutableParagraphStyle *style = [[NSMutableParagraphStyle alloc] init];
    style.alignment = NSTextAlignmentRight;
    button.attributedTitle = [[NSAttributedString alloc] initWithString:title attributes:@{
        NSFontAttributeName: [NSFont systemFontOfSize:11.0 weight:NSFontWeightMedium],
        NSForegroundColorAttributeName: NSColor.systemBlueColor,
        NSParagraphStyleAttributeName: style,
    }];
    return button;
}

- (void)buildSectionHeader {
    NSTextField *title = [NSTextField labelWithString:@"现在要做"];
    title.font = [NSFont systemFontOfSize:12.0 weight:NSFontWeightSemibold];
    title.textColor = NSColor.labelColor;

    NSView *spacer = [[NSView alloc] initWithFrame:NSZeroRect];
    [spacer setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];

    self.viewAllButton = [self linkButtonWithTitle:@"查看全部" action:@selector(openTodosFromPopover:)];
    self.viewAllButton.hidden = YES;
    self.viewAllButton.toolTip = @"在主窗口查看全部待办";

    NSStackView *row = [NSStackView stackViewWithViews:@[title, spacer, self.viewAllButton]];
    row.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    row.alignment = NSLayoutAttributeCenterY;
    row.spacing = 6.0;
    [self addFullWidthArrangedSubview:row];
}

- (void)buildRows {
    self.rowsCard = [[FlankerCardView alloc] initWithFrame:NSZeroRect];
    self.rowsCard.translatesAutoresizingMaskIntoConstraints = NO;
    self.rowsCard.layer.cornerRadius = 10.0;
    self.rowsCard.layer.masksToBounds = YES;

    self.rowsStack = [[NSStackView alloc] initWithFrame:NSZeroRect];
    self.rowsStack.translatesAutoresizingMaskIntoConstraints = NO;
    self.rowsStack.orientation = NSUserInterfaceLayoutOrientationVertical;
    self.rowsStack.alignment = NSLayoutAttributeLeading;
    self.rowsStack.spacing = 0.0;
    [self.rowsCard addSubview:self.rowsStack];
    [NSLayoutConstraint activateConstraints:@[
        [self.rowsStack.leadingAnchor constraintEqualToAnchor:self.rowsCard.leadingAnchor constant:8.0],
        [self.rowsStack.trailingAnchor constraintEqualToAnchor:self.rowsCard.trailingAnchor constant:-8.0],
        [self.rowsStack.topAnchor constraintEqualToAnchor:self.rowsCard.topAnchor constant:4.0],
        [self.rowsStack.bottomAnchor constraintEqualToAnchor:self.rowsCard.bottomAnchor constant:-4.0],
    ]];

    self.emptyLabel = [NSTextField labelWithString:@"正在读取待办…"];
    self.emptyLabel.font = [NSFont systemFontOfSize:12.0];
    self.emptyLabel.textColor = NSColor.secondaryLabelColor;
    self.emptyLabel.alignment = NSTextAlignmentCenter;
    self.emptyLabel.translatesAutoresizingMaskIntoConstraints = NO;
    [self.rowsStack addArrangedSubview:self.emptyLabel];
    [[self.emptyLabel.widthAnchor constraintEqualToAnchor:self.rowsStack.widthAnchor] setActive:YES];
    [[self.emptyLabel.heightAnchor constraintEqualToConstant:44.0] setActive:YES];

    [self addFullWidthArrangedSubview:self.rowsCard];
}

- (void)buildFooter {
    NSBox *separator = [[NSBox alloc] initWithFrame:NSZeroRect];
    separator.boxType = NSBoxSeparator;
    [self addFullWidthArrangedSubview:separator];

    NSButton *openButton = [NSButton buttonWithTitle:@"↗  打开主窗口" target:self action:@selector(openWindowFromPopover:)];
    openButton.bordered = NO;
    openButton.alignment = NSTextAlignmentLeft;
    openButton.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightMedium];
    openButton.toolTip = @"打开 Flanker 主窗口";
    openButton.accessibilityLabel = @"打开主窗口";
    [[openButton.heightAnchor constraintEqualToConstant:30.0] setActive:YES];
    [self addFullWidthArrangedSubview:openButton];
}

- (void)viewDidAppear {
    [super viewDidAppear];
    [self.view.window makeFirstResponder:self.quickAddField];
}

- (BOOL)control:(NSControl *)control textView:(NSTextView *)textView doCommandBySelector:(SEL)commandSelector {
    if (commandSelector == @selector(cancelOperation:)) {
        [flankerPopover close];
        return YES;
    }
    return NO;
}

- (void)prepareForDisplay {
    self.connectionLabel.stringValue = @"● 正在连接…";
    self.connectionLabel.textColor = NSColor.secondaryLabelColor;
    self.feedbackLabel.hidden = YES;
    self.quickAddField.enabled = YES;
    if (!self.hasSnapshot) {
        self.incompleteValueLabel.stringValue = @"—";
        self.todayValueLabel.stringValue = @"—";
        self.overdueValueLabel.stringValue = @"—";
        self.overdueValueLabel.textColor = NSColor.labelColor;
        self.emptyLabel.stringValue = @"正在读取待办…";
        self.emptyLabel.hidden = NO;
        self.errorLabel.hidden = YES;
        self.viewAllButton.hidden = YES;
        [self updatePopoverSize];
    }
}

- (void)applySnapshotJSON:(NSString *)json {
    NSData *data = [json dataUsingEncoding:NSUTF8StringEncoding];
    NSError *error = nil;
    id parsed = data ? [NSJSONSerialization JSONObjectWithData:data options:0 error:&error] : nil;
    NSDictionary *snapshot = [parsed isKindOfClass:[NSDictionary class]] ? (NSDictionary *)parsed : @{
        @"connected": @NO,
        @"incomplete_count": @0,
        @"today_count": @0,
        @"overdue_count": @0,
        @"items": @[],
        @"error": @"读取面板数据失败",
    };
    [self applySnapshot:snapshot];
    [self finishPendingDisplay];
}

- (void)applySnapshot:(NSDictionary *)snapshot {
    self.hasSnapshot = YES;
    BOOL connected = [snapshot[@"connected"] boolValue];
    self.connectionLabel.stringValue = connected ? @"● 已连接" : @"● 未连接";
    self.connectionLabel.textColor = connected ? NSColor.systemGreenColor : NSColor.systemRedColor;

    NSInteger incomplete = [snapshot[@"incomplete_count"] integerValue];
    NSInteger today = [snapshot[@"today_count"] integerValue];
    NSInteger overdue = [snapshot[@"overdue_count"] integerValue];
    self.incompleteValueLabel.stringValue = [NSString stringWithFormat:@"%ld", (long)incomplete];
    self.todayValueLabel.stringValue = [NSString stringWithFormat:@"%ld", (long)today];
    self.overdueValueLabel.stringValue = [NSString stringWithFormat:@"%ld", (long)overdue];
    self.overdueValueLabel.textColor = overdue > 0 ? NSColor.systemRedColor : NSColor.labelColor;

    NSString *errorMessage = [snapshot[@"error"] isKindOfClass:[NSString class]] ? snapshot[@"error"] : @"";
    self.errorLabel.stringValue = errorMessage;
    self.errorLabel.hidden = errorMessage.length == 0;

    NSArray *items = [snapshot[@"items"] isKindOfClass:[NSArray class]] ? snapshot[@"items"] : @[];
    self.viewAllButton.hidden = items.count == 0;
    [self renderRows:items];
    [self updatePopoverSize];
}

- (void)buildErrorLabelIfNeeded {
    if (self.errorLabel != nil) {
        return;
    }
    self.errorLabel = [NSTextField labelWithString:@""];
    self.errorLabel.font = [NSFont systemFontOfSize:11.0];
    self.errorLabel.textColor = NSColor.systemRedColor;
    self.errorLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    self.errorLabel.maximumNumberOfLines = 1;
    self.errorLabel.hidden = YES;
    [self addFullWidthArrangedSubview:self.errorLabel];
}

- (void)renderRows:(NSArray *)items {
    for (NSView *view in [self.rowsStack.arrangedSubviews copy]) {
        if (view == self.emptyLabel) {
            continue;
        }
        [self.rowsStack removeArrangedSubview:view];
        [view removeFromSuperview];
    }

    if (items.count == 0) {
        NSString *message = self.errorLabel.hidden ? @"现在没有待办" : @"暂无可显示的待办";
        self.emptyLabel.stringValue = message;
        self.emptyLabel.hidden = NO;
        return;
    }

    self.emptyLabel.hidden = YES;
    for (NSUInteger index = 0; index < items.count; index++) {
        NSDictionary *item = items[index];
        if (![item isKindOfClass:[NSDictionary class]]) {
            continue;
        }
        NSView *row = [self rowViewForItem:item];
        [self.rowsStack addArrangedSubview:row];
        [[row.widthAnchor constraintEqualToAnchor:self.rowsStack.widthAnchor] setActive:YES];
        if (index + 1 < items.count) {
            NSBox *separator = [[NSBox alloc] initWithFrame:NSZeroRect];
            separator.boxType = NSBoxSeparator;
            separator.translatesAutoresizingMaskIntoConstraints = NO;
            [self.rowsStack addArrangedSubview:separator];
            [[separator.widthAnchor constraintEqualToAnchor:self.rowsStack.widthAnchor] setActive:YES];
        }
    }
}

- (NSView *)rowViewForItem:(NSDictionary *)item {
    NSView *row = [[NSView alloc] initWithFrame:NSZeroRect];
    row.translatesAutoresizingMaskIntoConstraints = NO;
    row.wantsLayer = YES;
    row.layer.cornerRadius = 6.0;
    [[row.heightAnchor constraintEqualToConstant:40.0] setActive:YES];

    NSString *title = [item[@"title"] isKindOfClass:[NSString class]] ? item[@"title"] : @"";
    NSString *statusLabel = [item[@"status_label"] isKindOfClass:[NSString class]] ? item[@"status_label"] : @"";
    NSString *dueText = [item[@"due_text"] isKindOfClass:[NSString class]] ? item[@"due_text"] : @"";
    NSString *priority = [item[@"priority"] isKindOfClass:[NSString class]] ? item[@"priority"] : @"";
    BOOL overdue = [item[@"overdue"] boolValue];

    NSMutableParagraphStyle *titleStyle = [[NSMutableParagraphStyle alloc] init];
    titleStyle.lineBreakMode = NSLineBreakByTruncatingTail;
    NSMutableAttributedString *titleText = [[NSMutableAttributedString alloc] initWithString:@"○  " attributes:@{
        NSFontAttributeName: [NSFont systemFontOfSize:12.0],
        NSForegroundColorAttributeName: overdue ? NSColor.systemRedColor : NSColor.secondaryLabelColor,
        NSParagraphStyleAttributeName: titleStyle,
    }];
    [titleText appendAttributedString:[[NSAttributedString alloc] initWithString:title attributes:@{
        NSFontAttributeName: [NSFont systemFontOfSize:13.0 weight:NSFontWeightMedium],
        NSForegroundColorAttributeName: NSColor.labelColor,
        NSParagraphStyleAttributeName: titleStyle,
    }]];

    NSTextField *titleLabel = [NSTextField labelWithString:@""];
    titleLabel.attributedStringValue = titleText;
    titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
    titleLabel.maximumNumberOfLines = 1;

    NSMutableArray<NSString *> *metaParts = [NSMutableArray array];
    if (statusLabel.length > 0) {
        [metaParts addObject:statusLabel];
    }
    if (dueText.length > 0) {
        [metaParts addObject:dueText];
    }
    if (priority.length > 0) {
        [metaParts addObject:priority];
    }
    NSTextField *metaLabel = [NSTextField labelWithString:[metaParts componentsJoinedByString:@" · "]];
    metaLabel.translatesAutoresizingMaskIntoConstraints = NO;
    metaLabel.font = [NSFont systemFontOfSize:11.0];
    metaLabel.textColor = overdue ? NSColor.systemRedColor : NSColor.secondaryLabelColor;
    metaLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    metaLabel.maximumNumberOfLines = 1;

    NSStackView *copy = [NSStackView stackViewWithViews:@[titleLabel, metaLabel]];
    copy.translatesAutoresizingMaskIntoConstraints = NO;
    copy.orientation = NSUserInterfaceLayoutOrientationVertical;
    copy.alignment = NSLayoutAttributeLeading;
    copy.spacing = 1.0;
    [row addSubview:copy];
    [[titleLabel.widthAnchor constraintEqualToAnchor:copy.widthAnchor] setActive:YES];
    [[metaLabel.widthAnchor constraintEqualToAnchor:copy.widthAnchor] setActive:YES];

    NSButton *hit = [NSButton buttonWithTitle:@"" target:self action:@selector(openTodoFromPopover:)];
    hit.translatesAutoresizingMaskIntoConstraints = NO;
    hit.bordered = NO;
    hit.identifier = [item[@"id"] isKindOfClass:[NSString class]] ? item[@"id"] : @"";
    hit.toolTip = title;
    hit.accessibilityLabel = title;
    [row addSubview:hit];

    [NSLayoutConstraint activateConstraints:@[
        [copy.leadingAnchor constraintEqualToAnchor:row.leadingAnchor constant:8.0],
        [copy.trailingAnchor constraintEqualToAnchor:row.trailingAnchor constant:-8.0],
        [copy.centerYAnchor constraintEqualToAnchor:row.centerYAnchor],
        [hit.leadingAnchor constraintEqualToAnchor:row.leadingAnchor],
        [hit.trailingAnchor constraintEqualToAnchor:row.trailingAnchor],
        [hit.topAnchor constraintEqualToAnchor:row.topAnchor],
        [hit.bottomAnchor constraintEqualToAnchor:row.bottomAnchor],
    ]];
    return row;
}

- (void)updatePopoverSize {
    [self.view layoutSubtreeIfNeeded];
    CGFloat height = ceil(self.contentStack.fittingSize.height) + 28.0;
    height = MAX(210.0, MIN(height, 560.0));
    NSSize size = NSMakeSize(360.0, height);
    self.preferredContentSize = size;
    if (!flankerPopover.isShown) {
        self.view.frame = NSMakeRect(0.0, 0.0, size.width, size.height);
        [self.view layoutSubtreeIfNeeded];
        return;
    }
    NSSize currentSize = flankerPopover.contentSize;
    if (fabs(currentSize.width - size.width) > 0.5 || fabs(currentSize.height - size.height) > 0.5) {
        flankerPopover.contentSize = size;
    }
}

- (void)finishPendingDisplay {
    if (!flankerPopoverPendingShow || flankerPopover == nil || flankerStatusItem == nil) {
        return;
    }
    flankerPopoverPendingShow = NO;
    [flankerPopover showRelativeToRect:flankerStatusItem.button.bounds
                                ofView:flankerStatusItem.button
                         preferredEdge:NSRectEdgeMinY];
}

- (void)showFeedback:(NSString *)message {
    self.feedbackLabel.stringValue = message;
    self.feedbackLabel.hidden = message.length == 0;
    [self updatePopoverSize];
}

- (void)quickAddSubmitted:(id)sender {
    NSString *title = [self.quickAddField.stringValue stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    if (title.length == 0) {
        [self showFeedback:@"请输入待办标题"];
        return;
    }
    self.quickAddField.enabled = NO;
    self.feedbackLabel.hidden = YES;
    flankerPopoverQuickAdd((char *)[title UTF8String]);
}

- (void)handleQuickAddResult:(NSArray *)result {
    BOOL ok = [result.firstObject boolValue];
    NSString *message = result.count > 1 && [result[1] isKindOfClass:[NSString class]] ? result[1] : @"";
    self.quickAddField.enabled = YES;
    if (ok) {
        self.quickAddField.stringValue = @"";
        self.feedbackLabel.hidden = YES;
        [self updatePopoverSize];
        [self.view.window makeFirstResponder:self.quickAddField];
        return;
    }
    [self showFeedback:message.length > 0 ? message : @"创建待办失败"];
}

- (void)closePopover {
    NSPopover *popover = flankerPopover;
    if (popover != nil) {
        [popover close];
    }
}

- (void)openSettingsFromPopover:(id)sender {
    [self closePopover];
    flankerPopoverOpenSettings();
}

- (void)openTodosFromPopover:(id)sender {
    [self closePopover];
    flankerPopoverOpenTodos();
}

- (void)openWindowFromPopover:(id)sender {
    [self closePopover];
    flankerPopoverOpenWindow();
}

- (void)openTodoFromPopover:(NSButton *)sender {
    NSString *todoID = [sender.identifier isKindOfClass:[NSString class]] ? sender.identifier : @"";
    if (todoID.length == 0) {
        return;
    }
    [self closePopover];
    flankerPopoverOpenTodo((char *)[todoID UTF8String]);
}

@end

@interface FlankerStatusItemTarget : NSObject <NSPopoverDelegate>
- (void)statusItemClicked:(id)sender;
- (void)togglePopover;
- (void)discardPopover;
- (void)openFlanker:(id)sender;
- (void)openSettings:(id)sender;
- (void)openAbout:(id)sender;
- (void)quitFlanker:(id)sender;
@end

@implementation FlankerStatusItemTarget

- (void)statusItemClicked:(id)sender {
    if (flankerShowingStatusMenu) {
        return;
    }
    NSEvent *event = NSApp.currentEvent;
    if (event.type == NSEventTypeRightMouseUp) {
        [self showStatusMenu];
        return;
    }
    [self togglePopover];
}

- (void)togglePopover {
    NSTimeInterval now = NSProcessInfo.processInfo.systemUptime;
    if (flankerPopover != nil && flankerPopover.isShown) {
        [flankerPopover close];
        return;
    }
    if (flankerPopoverPendingShow) {
        [self discardPopover];
        return;
    }
    if (flankerPopoverLastClosedAt > 0.0 && now - flankerPopoverLastClosedAt < 0.25) {
        flankerPopoverLastClosedAt = 0.0;
        return;
    }
    flankerPopoverViewController = [[FlankerPopoverViewController alloc] init];
    flankerPopover = [[NSPopover alloc] init];
    flankerPopover.contentViewController = flankerPopoverViewController;
    flankerPopover.behavior = NSPopoverBehaviorTransient;
    flankerPopover.animates = NO;
    flankerPopover.delegate = self;
    [flankerPopoverViewController prepareForDisplay];
    flankerPopoverPendingShow = YES;
    flankerPopoverRefresh();
}

- (void)discardPopover {
    flankerPopoverPendingShow = NO;
    NSPopover *popover = flankerPopover;
    flankerPopover = nil;
    flankerPopoverViewController = nil;
    if (popover != nil) {
        popover.delegate = nil;
        [popover close];
    }
}

- (void)popoverDidClose:(NSNotification *)notification {
    if (notification.object != flankerPopover) {
        return;
    }
    flankerPopoverPendingShow = NO;
    flankerPopoverLastClosedAt = NSProcessInfo.processInfo.systemUptime;
    flankerPopover = nil;
    flankerPopoverViewController = nil;
}

- (void)showStatusMenu {
    if (flankerStatusMenu == nil || flankerStatusItem == nil) {
        return;
    }
    [self discardPopover];
    flankerShowingStatusMenu = YES;
    flankerStatusItem.menu = flankerStatusMenu;
    [flankerStatusItem.button performClick:nil];
    flankerStatusItem.menu = nil;
    flankerShowingStatusMenu = NO;
}

- (void)openFlanker:(id)sender {
    [self discardPopover];
    flankerStatusItemOpen();
}

- (void)openSettings:(id)sender {
    [self discardPopover];
    flankerStatusItemSettings();
}

- (void)openAbout:(id)sender {
    [self discardPopover];
    flankerStatusItemAbout();
}

- (void)quitFlanker:(id)sender {
    [self discardPopover];
    flankerStatusItemQuit();
}

@end

static NSImage *FlankerStatusImage(void) {
    NSImage *image = [[NSImage alloc] initWithSize:NSMakeSize(18.0, 18.0)];
    [image lockFocus];
    [[NSColor blackColor] setFill];

    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(4.5, 3.0, 3.2, 12.0)
                                     xRadius:1.5
                                     yRadius:1.5] fill];
    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(4.5, 12.0, 9.2, 3.0)
                                     xRadius:1.5
                                     yRadius:1.5] fill];
    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(4.5, 7.5, 6.8, 3.0)
                                     xRadius:1.5
                                     yRadius:1.5] fill];

    [image unlockFocus];
    [image setTemplate:YES];
    return image;
}

static void InstallStatusItem(void) {
    if (flankerStatusItem != nil) {
        return;
    }

    flankerStatusTarget = [[FlankerStatusItemTarget alloc] init];
    flankerStatusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    flankerStatusItem.button.image = FlankerStatusImage();
    flankerStatusItem.button.imagePosition = NSImageOnly;
    flankerStatusItem.button.toolTip = @"Flanker";
    flankerStatusItem.button.accessibilityLabel = @"Flanker";
    flankerStatusItem.button.target = flankerStatusTarget;
    flankerStatusItem.button.action = @selector(statusItemClicked:);
    [flankerStatusItem.button sendActionOn:(NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp)];

    flankerStatusMenu = [[NSMenu alloc] initWithTitle:@"Flanker"];
    [flankerStatusMenu setAutoenablesItems:NO];

    NSMenuItem *openItem = [[NSMenuItem alloc] initWithTitle:@"打开 Flanker"
                                                     action:@selector(openFlanker:)
                                              keyEquivalent:@""];
    [openItem setTarget:flankerStatusTarget];
    [flankerStatusMenu addItem:openItem];

    NSMenuItem *settingsItem = [[NSMenuItem alloc] initWithTitle:@"设置…"
                                                          action:@selector(openSettings:)
                                                   keyEquivalent:@","];
    [settingsItem setKeyEquivalentModifierMask:NSEventModifierFlagCommand];
    [settingsItem setTarget:flankerStatusTarget];
    [flankerStatusMenu addItem:settingsItem];

    NSMenuItem *aboutItem = [[NSMenuItem alloc] initWithTitle:@"关于 Flanker"
                                                       action:@selector(openAbout:)
                                                keyEquivalent:@""];
    [aboutItem setTarget:flankerStatusTarget];
    [flankerStatusMenu addItem:aboutItem];

    [flankerStatusMenu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"退出 Flanker"
                                                      action:@selector(quitFlanker:)
                                               keyEquivalent:@""];
    [quitItem setTarget:flankerStatusTarget];
    [flankerStatusMenu addItem:quitItem];

}

static void RemoveStatusItem(void) {
    if (flankerPopover != nil) {
        flankerPopover.delegate = nil;
        [flankerPopover close];
    }
    if (flankerStatusItem != nil) {
        [[NSStatusBar systemStatusBar] removeStatusItem:flankerStatusItem];
    }
    flankerPopover = nil;
    flankerPopoverViewController = nil;
    flankerStatusItem = nil;
    flankerStatusMenu = nil;
    flankerStatusTarget = nil;
}

void flanker_status_item_install(void) {
    if ([NSThread isMainThread]) {
        InstallStatusItem();
        return;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        InstallStatusItem();
    });
}

void flanker_status_item_remove(void) {
    if ([NSThread isMainThread]) {
        RemoveStatusItem();
        return;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        RemoveStatusItem();
    });
}

void flanker_popover_update(const char *jsonBytes) {
    if (flankerPopoverViewController == nil || jsonBytes == NULL) {
        return;
    }
    NSString *json = [[NSString alloc] initWithUTF8String:jsonBytes];
    if (json == nil) {
        return;
    }
    [flankerPopoverViewController performSelectorOnMainThread:@selector(applySnapshotJSON:)
                                                    withObject:json
                                                 waitUntilDone:NO];
}

void flanker_popover_quick_add_result(int ok, const char *messageBytes) {
    if (flankerPopoverViewController == nil) {
        return;
    }
    NSString *message = messageBytes != NULL ? [NSString stringWithUTF8String:messageBytes] : @"";
    NSArray *result = @[@(ok != 0), message ?: @""];
    [flankerPopoverViewController performSelectorOnMainThread:@selector(handleQuickAddResult:)
                                                    withObject:result
                                                 waitUntilDone:NO];
}
